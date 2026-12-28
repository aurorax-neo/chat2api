package responses

type ResponseUsage struct {
	InputTokens        int `json:"input_tokens"`
	InputTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	OutputTokens        int `json:"output_tokens"`
	OutputTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
	TotalTokens int `json:"total_tokens"`
}

type Response struct {
	ID                string         `json:"id"`
	Object            string         `json:"object"`
	CreatedAt         int64          `json:"created_at"`
	Status            string         `json:"status"`
	Error             interface{}    `json:"error"`
	IncompleteDetails interface{}    `json:"incomplete_details"`
	Model             string         `json:"model"`
	Output            []OutputItem   `json:"output"`
	ParallelToolCalls bool           `json:"parallel_tool_calls"`
	ConversationID    string         `json:"conversation_id,omitempty"`
	MessageID         string         `json:"message_id,omitempty"`
	Usage             *ResponseUsage `json:"usage,omitempty"`
}
