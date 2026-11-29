package managersplit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// parseSource parses one file of source for a check.
func parseSource(t *testing.T, src string) []*ast.File {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	return []*ast.File{file}
}

// names lists each finding as "kind name via".
func names(findings []Finding) []string {
	var out []string
	for _, f := range findings {
		out = append(out, strings.TrimSpace(f.Kind+" "+f.Name+" "+f.Via))
	}
	return out
}

// TestHandlerRefreshesReportsLiveStoreRefreshes checks a handler function calling Refresh or
// RefreshKind on a selector named LiveStore, or RefreshLiveStore, is reported once, and a refresh on
// anything else, or a live-store read, is not.
func TestHandlerRefreshesReportsLiveStoreRefreshes(t *testing.T) {
	files := parseSource(t, `package p
type H struct{ store *Config }
func (h *H) one() { h.store.LiveStore.Refresh(ctx, refs); h.store.LiveStore.Refresh(ctx, refs) }
func (h *H) kind() error { return h.store.LiveStore.RefreshKind(ctx, k) }
func inLiteral(c *Config) { go func() { c.LiveStore.Refresh(ctx, refs) }() }
func throughHelper(c *Config) error { return lib.RefreshLiveStore(ctx, c.LiveStore, refs) }
func otherRefresh(t *Token) { t.Refresh(ctx) }
func read(c *Config) { c.LiveStore.Get(k) }
`)
	got := names(HandlerRefreshes("p", files))
	want := []string{"handlerrefresh H.kind", "handlerrefresh H.one", "handlerrefresh inLiteral", "handlerrefresh throughHelper"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestManagerWritesFollowsCallsToTheWrite checks a manager method is reported when it writes the
// config store directly, through a local assigned from it (type assertion included), through
// another method of its receiver, through a package function, or through a configuration method
// that writes; and is not reported for a write through another local, a store read, a transaction
// wrapper on its own, a method no manager interface names, or a method of another type.
func TestManagerWritesFollowsCallsToTheWrite(t *testing.T) {
	lib := parseSource(t, `package lib
type Config struct{}
func (c *Config) AddProvider() error { return c.save() }
func (c *Config) save() error { return c.ConfigStore.UpdateProvidersConfig(ctx, nil) }
func (c *Config) Provider() any { return c.ConfigStore.GetProvider(ctx) }
`)
	writers := StoreWriters(lib, "Config")
	if want := map[string]bool{"AddProvider": true, "save": true}; len(writers) != len(want) || !writers["AddProvider"] || !writers["save"] {
		t.Fatalf("writers = %v, want %v", writers, want)
	}
	handlers := parseSource(t, `package handlers
type ThingManager interface {
	Direct() error
	ThroughMethod() error
	ThroughFunc() error
	ThroughConfig() error
	ThroughAlias() error
	ThroughAssertedAlias() error
	OtherLocal() error
	Reads() error
	Wraps() error
	Other() error
	Embedded
}
type Reader interface{ NotAManager() error }
`)
	methods := ManagerMethods(handlers)
	server := parseSource(t, `package server
type S struct{ Config *lib.Config }
func (s *S) Direct() error { return s.Config.ConfigStore.DeleteThing(ctx, id) }
func (s *S) ThroughMethod() error { return s.helper() }
func (s *S) helper() error { return s.Config.ConfigStore.UpsertThing(ctx, t) }
func (s *S) ThroughFunc() error { return write(s) }
func write(s *S) error { configStore := s.store(); return configStore.CreateThing(ctx, t) }
func (s *S) ThroughConfig() error { return s.Config.AddProvider() }
func (s *S) ThroughAlias() error { store := s.extra.ConfigStore; return store.DeleteAlias(ctx, id) }
func (s *S) ThroughAssertedAlias() error { es, _ := s.Config.ConfigStore.(Extra); return es.RevokeThing(ctx, id) }
func (s *S) OtherLocal() error { store := s.memory; return store.DeleteThing(ctx, id) }
func (s *S) Reads() error { _, err := s.Config.ConfigStore.GetThing(ctx, id); return err }
func (s *S) Wraps() error { return s.Config.ConfigStore.ExecuteTransaction(ctx, nil) }
func (s *S) NotAManager() error { return s.Config.ConfigStore.DeleteThing(ctx, id) }
func (o *Other) Direct() error { return o.Config.ConfigStore.DeleteThing(ctx, id) }
`)
	got := names(ManagerWrites("server", server, "S", methods, writers))
	want := []string{
		"managerwrite S.Direct ConfigStore.DeleteThing",
		"managerwrite S.ThroughAlias ConfigStore.DeleteAlias",
		"managerwrite S.ThroughAssertedAlias ConfigStore.RevokeThing",
		"managerwrite S.ThroughConfig Config.AddProvider",
		"managerwrite S.ThroughFunc ConfigStore.CreateThing",
		"managerwrite S.ThroughMethod ConfigStore.UpsertThing",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestConstructorsWithoutErrorReportsAConstructorWithoutAnErrorResult checks an exported
// New...Handler function is reported when its last result is not error, including one with no
// result, and is not reported when its last result is error, named or not; an unexported function,
// a method and a function not named New...Handler are skipped.
func TestConstructorsWithoutErrorReportsAConstructorWithoutAnErrorResult(t *testing.T) {
	files := parseSource(t, `package p
func NewAHandler() (*A, error) { return nil, nil }
func NewBHandler() *B { return nil }
func NewCHandler() {}
func NewDHandler() (*D, bool) { return nil, false }
func NewEHandler() (h *E, err error) { return }
func newFHandler() *F { return nil }
func (x *X) NewGHandler() *G { return nil }
func NewThing() *T { return nil }
func NewHHandler() (*H, myerror) { return nil, nil }
`)
	got := ConstructorsWithoutError(files)
	want := []string{"NewBHandler", "NewCHandler", "NewDHandler", "NewHHandler"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestRepositoryHandlerConstructorsReturnAnError fails on an exported New...Handler function in the
// handlers package whose last result is not error. Every handler constructor returns its error and
// refuses a missing required dependency, so the server logs a wiring fault at boot and goes on
// without that handler's routes.
func TestRepositoryHandlerConstructorsReturnAnError(t *testing.T) {
	files, err := ParseDir(filepath.Join("..", "..", "transports", "bifrost-http", "handlers"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range ConstructorsWithoutError(files) {
		t.Errorf("handler constructor without an error result: %s; return (handler, error) and refuse a missing required dependency", name)
	}
}

// TestRequiredNilChecksReportsACheckOnARefusedDependency checks a nil comparison in a method is
// reported when it is on a field the type's constructor fills from a dependency it refuses when
// nil, directly or as a refused field of that dependency, either way round and through ||; and is
// not reported for a dependency the constructor accepts as nil, a field of a refused dependency the
// constructor does not refuse, the receiver itself, or a method of another type.
func TestRequiredNilChecksReportsACheckOnARefusedDependency(t *testing.T) {
	files := parseSource(t, `package p
func NewAHandler(manager M, store *Config, optional O) (*AHandler, error) {
	if manager == nil {
		return nil, errMissing("a", "manager")
	}
	if store == nil || store.LiveStore == nil {
		return nil, errMissing("a", "store")
	}
	return &AHandler{manager: manager, store: store, optional: optional, inner: &inner{store: store}}, nil
}
func (h *AHandler) one() bool { return h.manager == nil }
func (h *AHandler) two() bool { return nil != h.store || h.store.LiveStore != nil }
func (h *AHandler) kept() bool { return h == nil || h.optional == nil || h.store.ConfigStore == nil }
func (g *inner) three() bool { return g.store == nil }
func (o *Other) four() bool { return o.manager == nil }
`)
	got := RequiredNilChecks(files)
	want := []string{"AHandler.one: h.manager", "AHandler.two: h.store", "AHandler.two: h.store.LiveStore", "inner.three: g.store"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestRepositoryHandlerMethodsHoldNoNilCheckOnARequiredDependency fails on a nil comparison, in a
// handler method, on a dependency the handler's constructor refuses when nil: the constructor
// guarantees it, so the check is dead. A dependency absent in some modes is accepted as nil by its
// constructor, which keeps its check out of this rule.
func TestRepositoryHandlerMethodsHoldNoNilCheckOnARequiredDependency(t *testing.T) {
	files, err := ParseDir(filepath.Join("..", "..", "transports", "bifrost-http", "handlers"))
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range RequiredNilChecks(files) {
		t.Errorf("nil check on a dependency the constructor requires: %s; remove it, the constructor refuses a nil one", check)
	}
}

// TestUnreadDependenciesReportsAFieldNoMethodReads checks a field a handler constructor fills
// straight from a parameter is reported when no method of the built type reads it, and is not
// reported when a method of the type, or of a struct embedding it, reads it, when the value is not
// a bare parameter, or when the function is not an exported New...Handler.
func TestUnreadDependenciesReportsAFieldNoMethodReads(t *testing.T) {
	files := parseSource(t, `package p
type AHandler struct{ ctx C; store S; logger L; resolver R; derived D }
type endpoint struct{ *AHandler }
func NewAHandler(ctx C, store S, logger L, resolver R) (*AHandler, error) {
	return &AHandler{ctx: ctx, store: store, logger: logger, resolver: resolver, derived: build(store)}, nil
}
func (h *AHandler) one() { h.store.Get() }
func (e *endpoint) two() { e.resolver.Resolve() }
func newBHandler(x X) (*B, error) { return &B{x: x}, nil }
func (o *Other) three() { o.logger.Info() }
`)
	got := UnreadDependencies(files)
	want := []string{"NewAHandler: AHandler.ctx", "NewAHandler: AHandler.logger"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestRepositoryHandlerConstructorsStoreNoUnreadDependency fails on a field a handler constructor
// fills from one of its parameters that no handler method reads: the parameter and the field go.
func TestRepositoryHandlerConstructorsStoreNoUnreadDependency(t *testing.T) {
	files, err := ParseDir(filepath.Join("..", "..", "transports", "bifrost-http", "handlers"))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range UnreadDependencies(files) {
		t.Errorf("handler constructor stores a dependency no method reads: %s; drop the parameter and the field", field)
	}
}

// TestSignInHandlerSitesReportsTheBootRule checks a sign-in constructor built through CreateHandler
// or called bare is reported, a sign-in constructor built through CreateSignInHandler, plain or
// through a package selector, is not, any other constructor built through CreateSignInHandler is
// reported, and a sign-in constructor nothing builds is reported.
func TestSignInHandlerSitesReportsTheBootRule(t *testing.T) {
	files := parseSource(t, `package p
func wire() {
	CreateSignInHandler(handlers.NewSessionHandler(store))
	server.CreateSignInHandler(NewIdentityHandler(store))
	CreateHandler(NewIdentityHandler(store))
	NewIdentityHandler(store)
	CreateSignInHandler(handlers.NewPromptsHandler(store))
	CreateHandler(handlers.NewConfigHandler(store))
}
`)
	got := SignInHandlerSites(files, map[string]bool{"NewSessionHandler": true, "NewIdentityHandler": true, "NewMissingHandler": true})
	want := []string{
		"NewIdentityHandler: a sign-in handler built without CreateSignInHandler; its constructor error must stop boot",
		"NewIdentityHandler: a sign-in handler built without CreateSignInHandler; its constructor error must stop boot",
		"NewMissingHandler: no CreateSignInHandler call builds this sign-in handler",
		"NewPromptsHandler: built through CreateSignInHandler but not a sign-in handler; build it through CreateHandler",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// TestRepositorySignInHandlersStopBoot fails when the server builds a sign-in handler, one whose
// routes the sign-in page reads to choose how to sign in or that start a dashboard session, other
// than through CreateSignInHandler, or another handler through it. A node without its sign-in
// handler comes up healthy with no way to sign in, so that constructor's error stops boot.
func TestRepositorySignInHandlersStopBoot(t *testing.T) {
	files, err := ParseDir(filepath.Join("..", "..", "transports", "bifrost-http", "server"))
	if err != nil {
		t.Fatal(err)
	}
	for _, site := range SignInHandlerSites(files, map[string]bool{"NewSessionHandler": true}) {
		t.Errorf("sign-in handler boot rule: %s", site)
	}
}

// TestCompareNamesUnlistedAndStaleEntries checks the allowlist is exact: a finding it does not
// name and an entry that names nothing are both reported, and an entry needs a group and a reason.
func TestCompareNamesUnlistedAndStaleEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allowlist.txt")
	write := func(lines ...string) {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	findings := []Finding{{Kind: HandlerRefresh, Package: "a", Name: "H.x"}, {Kind: ManagerWrite, Package: "b", Name: "S.Y", Via: "ConfigStore.DeleteY"}}
	write("# comment", "", "handlerrefresh\ta\tH.x\tqueued: moves to the manager", "managerwrite\tc\tS.Gone\tqueued: removed since")
	unlisted, stale, err := Compare(findings, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(unlisted) != 1 || unlisted[0].Name != "S.Y" {
		t.Fatalf("unlisted = %v, want S.Y", unlisted)
	}
	if len(stale) != 1 || !strings.Contains(stale[0], "S.Gone") {
		t.Fatalf("stale = %v, want the S.Gone entry", stale)
	}
	for _, entry := range []string{"handlerrefresh\ta\tH.x", "handlerrefresh\ta\tH.x\tqueued: ", "handlerrefresh\ta\tH.x\t: why"} {
		write(entry)
		if _, _, err := Compare(findings, path); err == nil {
			t.Fatalf("an entry without a group and a reason must be refused: %q", entry)
		}
	}
}

// TestRepositoryKeepsHandlersAndManagersApart fails on a handler that refreshes the live store
// and a manager method that writes the config store when the allowlist does not name it, and on
// an allowlist entry that no longer names one. A handler does the database work and calls its
// manager; a manager makes memory follow. When a crossing cannot move, add it to allowlist.txt
// with its group and reason.
func TestRepositoryKeepsHandlersAndManagersApart(t *testing.T) {
	root := filepath.Join("..", "..", "transports", "bifrost-http")
	parse := func(dir string) []*ast.File {
		files, err := ParseDir(filepath.Join(root, dir))
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	handlers, server, lib := parse("handlers"), parse("server"), parse("lib")
	findings := HandlerRefreshes("handlers", handlers)
	findings = append(findings, ManagerWrites("server", server, "BifrostHTTPServer", ManagerMethods(handlers), StoreWriters(lib, "Config"))...)
	unlisted, stale, err := Compare(findings, "allowlist.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range unlisted {
		t.Errorf("crossing between handler and manager: %s; move the database work into the handler and the memory work into the manager, or allowlist it with its reason", f)
	}
	for _, entry := range stale {
		t.Errorf("allowlist entry names nothing any more, remove it: %s", entry)
	}
}
