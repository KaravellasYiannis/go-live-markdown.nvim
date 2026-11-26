package contracts

const (
	MessageTypeRender         = "render"
	MessageTypeCursor         = "cursor"
	MessageTypeGoToLine       = "go_to_line"
	MessageTypeToggleCheckbox = "toggle_checkbox"
)

type IncomingMessage struct {
	Type string `json:"type"`
}

type GoToLineMessage struct {
	Type string `json:"type"`
	Line int    `json:"line"`
}

type ToggleCheckboxMessage struct {
	Type string `json:"type"`
	Line int    `json:"line"`
	Rev  uint64 `json:"rev"`
}

type TOCItem struct {
	ID    string `json:"id"`
	Text  string `json:"text"`
	Level int    `json:"level"`
	Line  int    `json:"line"`
}

type RenderMessage struct {
	Type     string    `json:"type"`
	HTML     string    `json:"html"`
	TOC      []TOCItem `json:"toc"`
	Filename string    `json:"filename"`
	Rev      uint64    `json:"rev"`
}

type CursorMessage struct {
	Type string `json:"type"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
	Rev  uint64 `json:"rev"`
}
