package cmd

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"kairo/internal/config"
	"kairo/internal/daemon"
	"kairo/internal/store"
)

var pairCmd = &cobra.Command{
	Use:   "pair",
	Short: "Pair the phone app over Tailscale",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if !cfg.Remote.Enabled {
			return fmt.Errorf("set remote.enabled: true in %s, then: systemctl --user restart kairo", config.Path("config.yaml"))
		}
		ip, err := daemon.TailscaleIP()
		if err != nil {
			return err
		}
		s, err := store.Open()
		if err != nil {
			return err
		}
		defer s.Close()
		fmt.Printf("In the Kairo app on your phone (with Tailscale on) enter:\n\n  Address  %s:%d\n  Code     %s\n\nThe code works once, for 5 minutes.\n",
			ip, cfg.Remote.Port, daemon.StartPairing(s))
		return nil
	},
}

var pairListCmd = &cobra.Command{
	Use:   "ls",
	Short: "List paired devices",
	RunE: func(cmd *cobra.Command, args []string) error {
		s, err := store.Open()
		if err != nil {
			return err
		}
		defer s.Close()
		list, err := s.Devices()
		if err != nil {
			return err
		}
		for _, d := range list {
			fmt.Printf("#%d %s, last seen %s\n", d.ID, d.Name, d.SeenAt.Local().Format("02 Jan 15:04"))
		}
		return nil
	},
}

var pairRemoveCmd = &cobra.Command{
	Use:   "remove <id>",
	Short: "Unpair a device, for example a lost phone",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return err
		}
		s, err := store.Open()
		if err != nil {
			return err
		}
		defer s.Close()
		found, err := s.RemoveDevice(id)
		if err == nil && !found {
			err = fmt.Errorf("no device #%d", id)
		}
		return err
	},
}

func init() {
	pairCmd.AddCommand(pairListCmd, pairRemoveCmd)
	rootCmd.AddCommand(pairCmd)
}
