package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/itsfabioroma/remarkable-cli/pkg/dark"
	"github.com/itsfabioroma/remarkable-cli/pkg/model"
	"github.com/itsfabioroma/remarkable-cli/pkg/transport"
	"github.com/spf13/cobra"
)

var darkSuffix string

var darkCmd = &cobra.Command{
	Use:   "dark <document>",
	Short: "Make a dark (white-on-black) copy of a PDF or EPUB on the device",
	Long: `Download a PDF or EPUB, invert it, and upload the copy next to the original
as "<name> (dark)". The original is untouched.

PDFs get a Difference-blended overlay, so text stays vector: selectable,
searchable and highlightable. Images come out as negatives. EPUBs get a
dark stylesheet and stay reflowable.

For new uploads use "put --dark"; for a dark notebook use "new --dark".`,
	Example: `  remarkable dark "Deep Work"
  remarkable dark "paper.pdf" --suffix " [night]"`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		t, err := getTransport()
		if err != nil {
			outputError(err)
			return err
		}
		defer t.Close()

		docs, err := t.ListDocuments()
		if err != nil {
			outputError(err)
			return err
		}
		matches := model.NewTree(docs).Find(args[0])
		if len(matches) == 0 {
			err := model.NewCLIError(model.ErrNotFound, t.Name(), fmt.Sprintf("%q not found", args[0]))
			outputError(err)
			return err
		}
		if len(matches) > 1 {
			err := model.NewCLIError(model.ErrConflict, t.Name(), fmt.Sprintf("ambiguous: %d docs named %q", len(matches), args[0]))
			outputError(err)
			return err
		}
		doc := matches[0]
		if doc.FileType != "pdf" && doc.FileType != "epub" {
			err := model.NewCLIError(model.ErrUnsupported, t.Name(), fmt.Sprintf("%q is a %s; only PDF and EPUB can be inverted (use \"new --dark\" for notebooks)", doc.Name, doc.FileType))
			outputError(err)
			return err
		}

		// download → temp file
		tmp, err := os.MkdirTemp("", "remarkable-dark-")
		if err != nil {
			return model.NewCLIError(model.ErrIO, "", err.Error())
		}
		defer os.RemoveAll(tmp)

		src := filepath.Join(tmp, "src."+doc.FileType)
		if err := downloadTo(t, doc.ID, doc.FileType, src); err != nil {
			outputError(err)
			return err
		}

		darkPath, cleanup, err := darkCopy(src)
		if err != nil {
			outputError(err)
			return err
		}
		defer cleanup()

		name := doc.Name + darkSuffix
		docID, err := uploadFile(t, darkPath, name, doc.Parent)
		if err != nil {
			outputError(err)
			return err
		}
		refreshIfSSH(t)

		output(map[string]any{"id": docID, "name": name, "source": doc.ID, "fileType": doc.FileType, "status": "uploaded"})
		return nil
	},
}

// darkCopy writes an inverted copy of a local PDF/EPUB to a temp file
func darkCopy(src string) (string, func(), error) {
	ext := strings.ToLower(filepath.Ext(src))
	tmp, err := os.MkdirTemp("", "remarkable-dark-")
	if err != nil {
		return "", nil, model.NewCLIError(model.ErrIO, "", err.Error())
	}
	cleanup := func() { os.RemoveAll(tmp) }
	out := filepath.Join(tmp, "dark"+ext)

	switch ext {
	case ".pdf":
		err = dark.InvertPDFFile(src, out)
	case ".epub":
		err = dark.InvertEPUBFile(src, out)
	default:
		err = fmt.Errorf("only PDF and EPUB supported")
	}
	if err != nil {
		cleanup()
		return "", nil, model.NewCLIError(model.ErrCorruptedData, "", fmt.Sprintf("cannot invert %s: %v", filepath.Base(src), err))
	}
	return out, cleanup, nil
}

func downloadTo(t transport.Transport, docID, fileType, path string) error {
	rc, err := t.ReadFile(docID, fileType)
	if err != nil {
		return err
	}
	defer rc.Close()

	f, err := os.Create(path)
	if err != nil {
		return model.NewCLIError(model.ErrIO, "", fmt.Sprintf("cannot create %s: %v", path, err))
	}
	if _, err := io.Copy(f, rc); err != nil {
		f.Close()
		return model.NewCLIError(model.ErrIO, "", fmt.Sprintf("download failed: %v", err))
	}
	return f.Close()
}

// refreshIfSSH restarts the UI after a raw SSH write so the new doc shows up;
// cloud uploads arrive through sync instead
func refreshIfSSH(t transport.Transport) {
	if s, ok := t.(*transport.SSHTransport); ok {
		s.RestartUI()
	}
}

func init() {
	darkCmd.Flags().StringVar(&darkSuffix, "suffix", " (dark)", "appended to the copy's name")
	rootCmd.AddCommand(darkCmd)
}
