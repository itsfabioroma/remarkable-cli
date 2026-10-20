package cmd

import (
	"errors"

	"github.com/itsfabioroma/remarkable-cli/pkg/darkmode"
	"github.com/itsfabioroma/remarkable-cli/pkg/model"
	"github.com/spf13/cobra"
)

var darkmodeCmd = &cobra.Command{
	Use:   "darkmode <on|off|status>",
	Short: "Temporarily invert the tablet display (supported Paper Pro firmware)",
	Long: `Invert the system display on supported Paper Pro firmware over SSH.

on and off restart the tablet UI. The setting uses only temporary runtime files
and resets on reboot. Any later UI process restart automatically uses the
stock display; run on again to re-enable darkmode.

While installed, the tablet's quick-settings menu has a Dark mode switch.
It switches between light and dark without restarting the UI. status reports
the running helper as active and the selected appearance as dark.

Only an explicitly supported xochitl build can be enabled. Use "dark" to create
an inverted document copy instead.`,
	Example: `  remarkable darkmode status
  remarkable darkmode on
  remarkable darkmode off`,
	Args:      cobra.ExactArgs(1),
	ValidArgs: []string{"on", "off", "status"},
	RunE: func(cmd *cobra.Command, args []string) error {
		if args[0] != "on" && args[0] != "off" && args[0] != "status" {
			return model.NewCLIError(model.ErrInvalidArgs, "", "darkmode requires on, off, or status")
		}
		sshT, err := getSSH()
		if err != nil {
			return err
		}
		defer sshT.Close()
		manager := darkmode.New(sshT)
		var status darkmode.Status
		switch args[0] {
		case "on":
			status, err = manager.On()
		case "off":
			status, err = manager.Off()
		case "status":
			status, err = manager.Status()
		}
		if err != nil {
			code := model.ErrIO
			switch {
			case errors.Is(err, darkmode.ErrUnsupported):
				code = model.ErrUnsupported
			case errors.Is(err, darkmode.ErrConflict):
				code = model.ErrConflict
			}
			return model.NewCLIError(code, "ssh", err.Error())
		}
		output(status)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(darkmodeCmd)
}
