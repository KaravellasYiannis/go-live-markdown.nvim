package app

import (
	"go-live-markdown/internal/contracts"
	"go-live-markdown/internal/render"
	httpserver "go-live-markdown/internal/transport/http"
)

type LivePreview struct {
	renderer *render.Renderer
	preview  *httpserver.PreviewServer
}

func NewLivePreview(addr string) *LivePreview {
	renderer := render.NewRenderer()
	return &LivePreview{
		renderer: renderer,
		preview:  httpserver.NewPreviewServer(addr, renderer.RenderShell()),
	}
}

func (s *LivePreview) URL() string {
	return s.preview.URL()
}

func (s *LivePreview) PublishSource(source []byte, path string) error {
	doc, err := s.renderer.ConvertDocumentWithSourcePath(source, path)
	if err != nil {
		return err
	}

	toc := make([]contracts.TOCItem, 0, len(doc.TOC))
	for _, item := range doc.TOC {
		toc = append(toc, contracts.TOCItem{
			ID:    item.ID,
			Text:  item.Text,
			Level: item.Level,
			Line:  item.Line,
		})
	}

	return s.preview.StartOrUpdate(doc.HTML, toc, path)
}

func (s *LivePreview) PublishCursor(line int, col int) error {
	return s.preview.UpdateCursor(contracts.CursorMessage{
		Type: contracts.MessageTypeCursor,
		Line: line,
		Col:  col,
	})
}

func (s *LivePreview) SetGoToLineHandler(fn func(contracts.GoToLineMessage)) {
	s.preview.SetGoToLineHandler(fn)
}

func (s *LivePreview) SetToggleCheckboxHandler(fn func(contracts.ToggleCheckboxMessage)) {
	s.preview.SetToggleCheckboxHandler(fn)
}
