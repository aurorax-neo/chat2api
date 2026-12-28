package responses

import "encoding/json"

type Event struct {
	EventID        string       `json:"event_id,omitempty"`
	SequenceNumber int          `json:"sequence_number,omitempty"`
	Type           string       `json:"type"`
	ResponseID     string       `json:"response_id,omitempty"`
	Response       *Response    `json:"response,omitempty"`
	OutputIndex    int          `json:"output_index,omitempty"`
	ContentIndex   int          `json:"content_index,omitempty"`
	ItemID         string       `json:"item_id,omitempty"`
	Item           *OutputItem  `json:"item,omitempty"`
	Part           *ContentPart `json:"part,omitempty"`
	Delta          string       `json:"delta,omitempty"`
	Text           string       `json:"text,omitempty"`
	Name           string       `json:"name,omitempty"`
	CallID         string       `json:"call_id,omitempty"`
	Arguments      string       `json:"arguments,omitempty"`
	SummaryIndex   *int         `json:"summary_index,omitempty"`
}

// IntPtr 返回指向整数的指针（用于 sequence index 0 也要输出的字段）。
func IntPtr(v int) *int { return &v }

func CreatedEvent(responseID string, model string, created int64) Event {
	return Event{EventID: EventID(), Type: "response.created", Response: &Response{
		ID:                responseID,
		Object:            "response",
		CreatedAt:         created,
		Status:            "in_progress",
		Error:             nil,
		IncompleteDetails: nil,
		Model:             model,
		Output:            []OutputItem{},
		ParallelToolCalls: false,
	}}
}

func InProgressEvent(responseID string, model string, created int64) Event {
	return Event{EventID: EventID(), Type: "response.in_progress", Response: &Response{
		ID:                responseID,
		Object:            "response",
		CreatedAt:         created,
		Status:            "in_progress",
		Error:             nil,
		IncompleteDetails: nil,
		Model:             model,
		Output:            []OutputItem{},
		ParallelToolCalls: false,
	}}
}

func CompletedEvent(responseID string, model string, created int64, output []OutputItem) Event {
	return Event{EventID: EventID(), Type: "response.completed", Response: &Response{
		ID:                responseID,
		Object:            "response",
		CreatedAt:         created,
		Status:            "completed",
		Error:             nil,
		IncompleteDetails: nil,
		Model:             model,
		Output:            output,
		ParallelToolCalls: false,
	}}
}

func IncompleteEvent(responseID string, model string, created int64, reason string, output []OutputItem) Event {
	if reason == "" {
		reason = "max_output_tokens"
	}
	return Event{EventID: EventID(), Type: "response.incomplete", Response: &Response{
		ID:                responseID,
		Object:            "response",
		CreatedAt:         created,
		Status:            "incomplete",
		Error:             nil,
		IncompleteDetails: map[string]string{"reason": reason},
		Model:             model,
		Output:            output,
		ParallelToolCalls: false,
	}}
}

func FailedEvent(responseID string, model string, created int64, code, message string) Event {
	if code == "" {
		code = "server_error"
	}
	return Event{EventID: EventID(), Type: "response.failed", Response: &Response{
		ID:        responseID,
		Object:    "response",
		CreatedAt: created,
		Status:    "failed",
		Error:     map[string]string{"code": code, "message": message},
		Model:     model,
		Output:    []OutputItem{},
	}}
}

func OutputItemAddedEvent(responseID string, outputIndex int, item *OutputItem) Event {
	return Event{EventID: EventID(), Type: "response.output_item.added", ResponseID: responseID, OutputIndex: outputIndex, Item: item}
}

func ContentPartAddedEvent(responseID string, itemID string, outputIndex int, contentIndex int, part ContentPart) Event {
	return Event{EventID: EventID(), Type: "response.content_part.added", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, ContentIndex: contentIndex, Part: &part}
}

func ContentPartDoneEvent(responseID string, itemID string, outputIndex int, contentIndex int, part ContentPart) Event {
	return Event{EventID: EventID(), Type: "response.content_part.done", ResponseID: responseID, ItemID: itemID, OutputIndex: outputIndex, ContentIndex: contentIndex, Part: &part}
}

func SSE(event Event) string {
	data, _ := json.Marshal(event)
	if event.Type == "" {
		return "data: " + string(data) + "\n\n"
	}
	return "event: " + event.Type + "\ndata: " + string(data) + "\n\n"
}
