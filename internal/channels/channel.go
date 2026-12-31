package channels

import "context"

type Incoming struct {
	Channel string
	Text    string
}

type Button struct {
	Label string
	Data  string
}

type Update struct {
	Text    string
	Buttons []Button
	Urgent  bool
	Asks    bool   // an approval question, which the phone app shows by itself
	Rings   bool   // a timed reminder, which the phone app rings for by itself
	Page    string // what the phone app opens: "today" or a session, empty for home
}

type Channel interface {
	Name() string
	Start(ctx context.Context, on func(Incoming)) error
	Send(ctx context.Context, u Update) error
	SendFile(ctx context.Context, path, caption string) error
}
