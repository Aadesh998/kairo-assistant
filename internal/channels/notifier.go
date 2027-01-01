package channels

import (
	"context"
	"errors"
	"os"
	"time"

	"kairo/internal/config"
)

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
	Page    string // what the phone app opens: a page or a session, empty for home
}

// Notifier tells the owner things: in the apps always, on Telegram only while
// they allow it.
type Notifier struct {
	OnSend  func(u Update) // the apps
	Allowed func() bool    // the owner's Telegram switch

	telegram *Telegram // nil when it is not set up
	cfg      config.Notify
	log      func(kind, text string)
}

func NewNotifier(cfg *config.Config, log func(kind, text string)) *Notifier {
	n := &Notifier{cfg: cfg.Notify, log: log}
	if t := cfg.Channels.Telegram; t.Enabled {
		n.telegram = NewTelegram(os.Getenv("TELEGRAM_BOT_TOKEN"), t.OwnerChatID)
	}
	return n
}

func (n *Notifier) HasTelegram() bool { return n.telegram != nil }

// TelegramOn is the one check before anything goes to or comes from Telegram.
func (n *Notifier) TelegramOn() bool {
	return n.telegram != nil && n.Allowed != nil && n.Allowed()
}

var switchCheck = 3 * time.Second

// Start reads Telegram messages while the owner allows it.
func (n *Notifier) Start(ctx context.Context, on func(Incoming)) {
	if n.telegram == nil {
		return
	}
	go func() {
		for ctx.Err() == nil {
			pause := switchCheck
			if n.TelegramOn() {
				run, cancel := context.WithCancel(ctx)
				go n.cancelWhenOff(run, cancel)
				if err := n.telegram.Start(run, on); err != nil && run.Err() == nil {
					n.log("error", "telegram: "+err.Error())
					pause = 15 * time.Second
				}
				cancel()
			}
			select {
			case <-ctx.Done():
			case <-time.After(pause):
			}
		}
	}()
}

func (n *Notifier) cancelWhenOff(ctx context.Context, cancel context.CancelFunc) {
	tick := time.NewTicker(switchCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !n.TelegramOn() {
				cancel()
				return
			}
		}
	}
}

func (n *Notifier) Send(ctx context.Context, u Update) {
	if !u.Urgent && quiet(n.cfg.QuietFrom, n.cfg.QuietTo, time.Now()) {
		n.log("notify", "held (quiet hours): "+u.Text)
		return
	}
	if n.OnSend != nil && !u.Asks {
		n.OnSend(u)
	}
	n.Telegram(ctx, u)
}

// Telegram sends to Telegram only, for the answer to a message from there.
func (n *Notifier) Telegram(ctx context.Context, u Update) error {
	if !n.TelegramOn() {
		return errors.New("Telegram is off. Turn it on in the app's Settings")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := n.telegram.Send(ctx, u); err != nil {
		n.log("error", "send telegram: "+err.Error())
		return err
	}
	n.log("notify", "telegram: "+firstLine(u.Text))
	return nil
}

// TelegramFile also sends a file to Telegram. The app has it either way.
func (n *Notifier) TelegramFile(ctx context.Context, path, name, caption string) {
	if !n.TelegramOn() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := n.telegram.SendFile(ctx, path, name, caption); err != nil {
		n.log("error", "send file telegram: "+err.Error())
		return
	}
	n.log("notify", "telegram: file "+name)
}

func quiet(from, to string, now time.Time) bool {
	if from == "" || to == "" {
		return false
	}
	clock := now.Format("15:04")
	if from < to {
		return clock >= from && clock < to
	}
	return clock >= from || clock < to
}

func firstLine(text string) string {
	for i, r := range text {
		if r == '\n' {
			return text[:i]
		}
	}
	return text
}
