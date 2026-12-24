package lsp

import "encoding/json"

type inner struct{ events chan func() }

func newInner(s *server, with string) (*inner, error)                   { return nil, nil }
func (i *inner) stop()                                                  {}
func (i *inner) send(m *message)                                        {}
func (i *inner) pass(m *message)                                        {}
func (i *inner) answered(id string, m *message)                         {}
func (i *inner) initialize(m *message, caps map[string]any)             {}
func (i *inner) ask(m *message, some bool, j func(json.RawMessage) any) {}
