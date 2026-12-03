package databricks

import (
	"encoding/base64"
	"slices"
	"strings"

	providerUtils "github.com/maximhq/bifrost/core/providers/utils"
	schemas "github.com/maximhq/bifrost/core/schemas"
)

const (
	// skipThoughtSignatureValidator is Google's placeholder signature for a Gemini function call no Gemini model signed.
	skipThoughtSignatureValidator = "skip_thought_signature_validator"
	// signatureDetailIDPrefix prefixes the tool call id on the reasoning_details entry holding its signature, as the Gemini provider does.
	signatureDetailIDPrefix = "tool_call_"
)

// liftThoughtSignatures moves each tool call's thoughtSignature into the two carriers the Gemini provider uses: the ID as
// "<id>_ts_<base64url signature>", and a reasoning.encrypted reasoning_details entry with id "tool_call_<id>".
func liftThoughtSignatures(response *schemas.BifrostChatResponse) {
	for i := range response.Choices {
		choice := &response.Choices[i]
		if choice.ChatNonStreamResponseChoice != nil && choice.Message != nil && choice.Message.ChatAssistantMessage != nil {
			message := choice.Message.ChatAssistantMessage
			message.ReasoningDetails = liftToolCallSignatures(message.ToolCalls, message.ReasoningDetails, false)
		}
		if choice.ChatStreamResponseChoice != nil && choice.Delta != nil {
			choice.Delta.ReasoningDetails = liftToolCallSignatures(choice.Delta.ToolCalls, choice.Delta.ReasoningDetails, true)
		}
	}
}

// liftToolCallSignatures returns details with an entry appended for each signed tool call. A streamed entry takes index
// 1 + the tool call's index: index 0 is the reasoning-text entry, and stream accumulators merge entries by index.
func liftToolCallSignatures(toolCalls []schemas.ChatAssistantMessageToolCall, details []schemas.ChatReasoningDetails, streamed bool) []schemas.ChatReasoningDetails {
	for i := range toolCalls {
		toolCall := &toolCalls[i]
		if toolCall.ThoughtSignature == nil {
			continue
		}
		signature := *toolCall.ThoughtSignature
		toolCall.ThoughtSignature = nil
		// An id already holding the separator could not be split back apart.
		if toolCall.ID == nil || strings.Contains(*toolCall.ID, providerUtils.ThoughtSignatureSeparator) {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(signature)
		if err != nil || len(raw) == 0 {
			continue
		}
		index := len(details)
		if streamed {
			index = 1 + int(toolCall.Index)
		}
		details = append(details, schemas.ChatReasoningDetails{
			ID:        new(signatureDetailIDPrefix + *toolCall.ID),
			Index:     index,
			Type:      schemas.BifrostReasoningDetailsTypeEncrypted,
			Signature: new(signature),
		})
		toolCall.ID = new(*toolCall.ID + providerUtils.ThoughtSignatureSeparator + base64.RawURLEncoding.EncodeToString(raw))
	}
	return details
}

// withThoughtSignatures returns a copy of request in Databricks' wire shape: a Gemini tool call's
// signature moves from its "_ts_" ID, or else its reasoning_details entry, into thoughtSignature, a
// current-turn Gemini 3 step that no Gemini model signed gets Google's placeholder, and no other tool
// call carries thoughtSignature.
func withThoughtSignatures(ctx *schemas.BifrostContext, request *schemas.BifrostChatRequest) *schemas.BifrostChatRequest {
	if request == nil || !slices.ContainsFunc(request.Input, hasToolCalls) {
		return request
	}
	gemini := schemas.IsGeminiModelFamily(ctx, request.Model)
	if !gemini && !slices.ContainsFunc(request.Input, carriesThoughtSignature) {
		return request
	}
	// Gemini 3 rejects an unsigned function call only after the last user message.
	placeholderFrom := len(request.Input)
	if gemini && schemas.IsGemini3PlusModel(request.Model) {
		placeholderFrom = 0
		for i := len(request.Input) - 1; i >= 0; i-- {
			if request.Input[i].Role == schemas.ChatMessageRoleUser {
				placeholderFrom = i + 1
				break
			}
		}
	}

	messages := slices.Clone(request.Input)
	for i := range messages {
		message := &messages[i]
		if gemini && message.ChatToolMessage != nil && message.ChatToolMessage.ToolCallID != nil &&
			strings.Contains(*message.ChatToolMessage.ToolCallID, providerUtils.ThoughtSignatureSeparator) {
			toolMessage := *message.ChatToolMessage
			toolMessage.ToolCallID = new(providerUtils.StripThoughtSignature(*toolMessage.ToolCallID))
			message.ChatToolMessage = &toolMessage
		}
		if message.ChatAssistantMessage == nil || len(message.ChatAssistantMessage.ToolCalls) == 0 {
			continue
		}
		assistant := *message.ChatAssistantMessage
		assistant.ToolCalls = slices.Clone(assistant.ToolCalls)
		signed := false
		for j := range assistant.ToolCalls {
			toolCall := &assistant.ToolCalls[j]
			toolCall.ThoughtSignature = nil
			if !gemini || toolCall.ID == nil {
				continue
			}
			base, encoded, found := strings.Cut(*toolCall.ID, providerUtils.ThoughtSignatureSeparator)
			if !found {
				// An id without the signature falls back to the reasoning_details entry recorded for it.
				for _, detail := range assistant.ReasoningDetails {
					if detail.Type != schemas.BifrostReasoningDetailsTypeEncrypted || detail.ID == nil || detail.Signature == nil || *detail.Signature == "" {
						continue
					}
					if id, ok := strings.CutPrefix(*detail.ID, signatureDetailIDPrefix); ok && id == *toolCall.ID {
						toolCall.ThoughtSignature = new(*detail.Signature)
						signed = true
						break
					}
				}
				continue
			}
			toolCall.ID = new(base)
			raw, err := base64.RawURLEncoding.DecodeString(encoded)
			if err != nil || len(raw) == 0 {
				continue
			}
			signature := base64.StdEncoding.EncodeToString(raw)
			// The placeholder travels as its literal text, never base64-encoded.
			if string(raw) == skipThoughtSignatureValidator {
				signature = skipThoughtSignatureValidator
			}
			toolCall.ThoughtSignature = new(signature)
			signed = true
		}
		if !signed && i >= placeholderFrom {
			assistant.ToolCalls[0].ThoughtSignature = new(skipThoughtSignatureValidator)
		}
		message.ChatAssistantMessage = &assistant
	}
	requestCopy := *request
	requestCopy.Input = messages
	return &requestCopy
}

func hasToolCalls(message schemas.ChatMessage) bool {
	return message.ChatAssistantMessage != nil && len(message.ChatAssistantMessage.ToolCalls) > 0
}

func carriesThoughtSignature(message schemas.ChatMessage) bool {
	return message.ChatAssistantMessage != nil && slices.ContainsFunc(message.ChatAssistantMessage.ToolCalls, func(toolCall schemas.ChatAssistantMessageToolCall) bool {
		return toolCall.ThoughtSignature != nil
	})
}
