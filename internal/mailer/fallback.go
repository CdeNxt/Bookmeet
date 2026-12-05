package mailer

import (
	"context"
	"log/slog"
)

// Fallback sends through First and, if that fails, through Then. It exists for one case:
// an owner's own Gmail as the sender of guest emails, with the BookMeet sender behind it
// (the owner's spec: "if it fails or is disconnected, the email goes from BookMeet").
// It is not a way to choose between configured transports: BuildMailer does that, by
// credentials, with no fallback.
type Fallback struct {
	First  Mailer
	Then   Mailer
	Logger *slog.Logger
	Name   string // what First is, for the log
}

func (f *Fallback) Send(ctx context.Context, msg Message) error {
	err := f.First.Send(ctx, msg)
	if err == nil {
		return nil
	}
	if f.Logger != nil {
		f.Logger.WarnContext(ctx, "mailer: falling back", "from", f.Name, "error", err)
	}
	return f.Then.Send(ctx, msg)
}
