package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"kairo/internal/app"
	"kairo/internal/config"
	"kairo/internal/daemon"
	"kairo/internal/persona"
	"kairo/internal/store"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show if Kairo is running and what is coming next",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		p, err := persona.Load()
		if err != nil {
			return err
		}
		s, err := store.Open()
		if err != nil {
			return err
		}
		defer s.Close()

		state := "stopped"
		if pid, ok := daemon.RunningPID(); ok {
			state = fmt.Sprintf("running (pid %d)", pid)
		}
		fmt.Println("daemon: " + state)
		telegram := "off"
		if cfg.Channels.Telegram.Enabled && s.Get(app.TelegramKey) == "on" {
			telegram = "on"
		}
		voiceText := "voice: on (Space + K)"
		if !cfg.Voice.Enabled {
			voiceText = "voice: off (text only)"
		}
		fmt.Printf("%s   telegram: %s\n", voiceText, telegram)

		mailText := "off"
		if cfg.Mail.Enabled {
			mailText = "watching " + cfg.Mail.Address
		}
		calendarText := "off"
		if cfg.Calendar.Enabled {
			calendarText = "on (" + cfg.Calendar.CalendarID + ")"
		}
		fmt.Printf("mail: %s   calendar: %s\n", mailText, calendarText)

		clock := time.Now().Format("15:04")
		for _, r := range p.Routine {
			if r.At > clock {
				fmt.Printf("next: %s %s\n", r.At, r.Label())
				break
			}
		}
		tasks, _ := s.OpenTasks()
		scores, _ := s.Scores()
		auto := 0
		for _, sc := range scores {
			if sc.Score >= cfg.Learning.AutoScore && sc.Count >= cfg.Learning.AutoCount {
				auto++
			}
		}
		fmt.Printf("tasks: %d open   learning: %d actions tracked, %d auto-approved\n", len(tasks), len(scores), auto)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(statusCmd)
}
