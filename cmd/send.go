package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"kairo/internal/chat"
)

var sendCmd = &cobra.Command{
	Use:   "send <file>...",
	Short: "Send files to your phone, for example an APK",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		client := http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "unix", chat.SocketPath())
		}}}
		for _, name := range args {
			path, err := filepath.Abs(name)
			if err != nil {
				return err
			}
			body, _ := json.Marshal(map[string]string{"path": path})
			resp, err := client.Post("http://kairo/api/send", "application/json", bytes.NewReader(body))
			if err != nil {
				return fmt.Errorf("is Kairo running? %w", err)
			}
			text, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return errors.New(strings.TrimSpace(string(text)))
			}
			var out struct{ How string }
			json.Unmarshal(text, &out)
			fmt.Println(out.How)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(sendCmd)
}
