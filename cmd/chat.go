package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"kairo/internal/tui"
)

const appClass = "dev.kairo.kairo_app"

var chatCmd = &cobra.Command{
	Use:   "chat",
	Short: "Chat in the terminal, with Tasks and Activity tabs",
	RunE: func(cmd *cobra.Command, args []string) error {
		return tui.RunChat()
	},
}

// openChatWindow focuses the desktop app if it is open, or starts it.
func openChatWindow() error {
	if address := chatWindow(); address != "" {
		return exec.Command("hyprctl", "dispatch", `hl.dsp.focus({ window = "address:`+address+`" })`).Run()
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	launch := exec.Command("setsid", filepath.Join(home, ".local/share/kairo-app/kairo_app")) // where `make desktop` puts it
	if _, err := os.Stat(launch.Args[1]); err != nil {
		// Space + K has no terminal to print an error in.
		exec.Command("notify-send", "Kairo", "The desktop app is not installed. Run: make desktop").Run()
		return errors.New("the desktop app is not installed; run `make desktop`")
	}
	if err := launch.Start(); err != nil {
		return err
	}
	return launch.Process.Release()
}

func chatWindow() string {
	out, err := exec.Command("hyprctl", "clients", "-j").Output()
	if err != nil {
		return ""
	}
	var clients []struct {
		Address string `json:"address"`
		Class   string `json:"class"`
	}
	json.Unmarshal(out, &clients)
	for _, c := range clients {
		if c.Class == appClass {
			return c.Address
		}
	}
	return ""
}

func init() {
	rootCmd.AddCommand(chatCmd)
}
