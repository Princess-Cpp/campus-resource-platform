// Package assistant turns conversation into proposals. Only confirmed proposals
// can issue writes; business decisions always belong to the public HTTP APIs.
package assistant

import (
	"context"
	"encoding/json"
)

type Caller interface {
	Call(ctx context.Context, method, path string, body json.RawMessage, key string) (json.RawMessage, error)
}

type Intent struct {
	Action      string `json:"action,omitempty"`
	Date        string `json:"date,omitempty"`
	Start       string `json:"start,omitempty"`
	End         string `json:"end,omitempty"`
	Area        string `json:"area,omitempty"`
	Room        string `json:"room,omitempty"`
	Seat        string `json:"seat,omitempty"`
	Target      string `json:"target,omitempty"`
	Purpose     string `json:"purpose,omitempty"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category,omitempty"`
	Urgency     string `json:"urgency,omitempty"`
	Attendees   int    `json:"attendees,omitempty"`
	Outlet      bool   `json:"outlet,omitempty"`
}
type Result struct {
	Message   string
	Options   []Option
	Operation *Operation
	Links     []Link
	Done      bool
}
type Link struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}
type Option struct {
	Label  string
	Intent Intent
}
type Operation struct {
	Action, Path, Summary string
	Body                  json.RawMessage
}
