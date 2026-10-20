package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/itsfabioroma/remarkable-cli/pkg/dark"
	"github.com/itsfabioroma/remarkable-cli/pkg/encoding/rm"
	"github.com/itsfabioroma/remarkable-cli/pkg/transport"
	"github.com/spf13/cobra"
)

var (
	newParent    string
	newDark      bool
	newDarkPages int
)

var newCmd = &cobra.Command{
	Use:   "new <name>",
	Short: "Create a new notebook with one blank page",
	Long: `Creates a notebook exactly like the tablet does: .metadata, .content (with the
tablet's author in the uuid map and a fractional page index), .local and a blank
v6 page. The UI is restarted so it shows up.

--dark creates a PDF of black pages instead: write on it with the white or
colour pens. (Dark templates would be native, but the tablet only lets
Connect subscribers apply custom templates.)`,
	Example: `  remarkable new "Ideas"
  remarkable new "Ideas" --parent Work
  remarkable new "Night notes" --dark --pages 200`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		sshT, err := getSSH()
		if err != nil {
			return err
		}
		defer sshT.Close()

		parent := ""
		if newParent != "" {
			p, err := findDoc(sshT, newParent)
			if err != nil {
				return err
			}
			if p.Type != "CollectionType" {
				return fmt.Errorf("%q is not a folder", newParent)
			}
			parent = p.ID
		}

		if newDark {
			return newDarkNotebook(sshT, args[0], parent)
		}

		author, err := resolveAuthor(sshT, "")
		if err != nil {
			return err
		}

		docID, pageID := uuid.New().String(), uuid.New().String()
		page := rm.NewPage(author, rm.PaperPro).Encode()
		meta, content := newNotebookFiles(args[0], parent, pageID, author, len(page))

		base := "/home/root/.local/share/remarkable/xochitl"
		dir := filepath.Join(base, docID)
		sshT.RunCommand(fmt.Sprintf("mkdir -p %q", dir))

		// page first, metadata last: the library only lists complete documents
		writes := []struct {
			path string
			data []byte
		}{
			{filepath.Join(dir, pageID+".rm"), page},
			{filepath.Join(base, docID+".content"), content},
			{filepath.Join(base, docID+".local"), []byte("{\n    \"contentFormatVersion\": 2\n}\n")},
			{filepath.Join(base, docID+".metadata"), meta},
		}
		for _, w := range writes {
			if err := sshT.WriteRawFile(w.path, w.data); err != nil {
				return err
			}
		}

		sshT.RestartUI()
		output(map[string]any{
			"id":     docID,
			"name":   args[0],
			"parent": parent,
			"pageId": pageID,
			"author": author.String(),
			"status": "created",
		})
		return nil
	},
}

// newDarkNotebook uploads a black-page PDF to write on
func newDarkNotebook(sshT *transport.SSHTransport, name, parent string) error {
	tmp, err := os.MkdirTemp("", "remarkable-dark-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	path := filepath.Join(tmp, "notebook.pdf")
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := dark.BlackPDF(newDarkPages, f); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	docID, err := uploadFile(sshT, path, name, parent)
	if err != nil {
		return err
	}
	sshT.RestartUI()
	output(map[string]any{
		"id":     docID,
		"name":   name,
		"parent": parent,
		"pages":  newDarkPages,
		"dark":   true,
		"status": "created",
	})
	return nil
}

// newNotebookFiles renders .metadata and .content the way xochitl writes them
func newNotebookFiles(name, parent, pageID string, author uuid.UUID, pageBytes int) ([]byte, []byte) {
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	meta := map[string]any{
		"createdTime":    now,
		"lastModified":   now,
		"lastOpened":     now,
		"lastOpenedPage": 0,
		"new":            false,
		"parent":         parent,
		"pinned":         false,
		"source":         "",
		"type":           "DocumentType",
		"visibleName":    name,
	}

	// author 1 = this tablet; clock: template 1:1, index 1:2 (as on device)
	content := map[string]any{
		"cPages": map[string]any{
			"lastOpened": map[string]any{"timestamp": "1:2", "value": pageID},
			"original":   map[string]any{"timestamp": "0:0", "value": -1},
			"pages": []any{map[string]any{
				"id":       pageID,
				"idx":      map[string]any{"timestamp": "1:2", "value": "ba"},
				"modifed":  now,
				"template": map[string]any{"timestamp": "1:1", "value": "Blank"},
			}},
			"uuids": []any{map[string]any{"first": author.String(), "second": 1}},
		},
		"coverPageNumber":       -1,
		"customZoomCenterX":     0,
		"customZoomCenterY":     1080,
		"customZoomOrientation": "portrait",
		"customZoomPageHeight":  2160,
		"customZoomPageWidth":   1620,
		"customZoomScale":       1,
		"documentMetadata":      map[string]any{},
		"extraMetadata":         map[string]any{},
		"fileType":              "notebook",
		"fontName":              "",
		"formatVersion":         2,
		"lineHeight":            -1,
		"orientation":           "portrait",
		"pageCount":             1,
		"pageTags":              []any{},
		"sizeInBytes":           strconv.Itoa(pageBytes),
		"tags":                  []any{},
		"textAlignment":         "justify",
		"textScale":             1,
		"zoomMode":              "bestFit",
	}
	m, _ := json.MarshalIndent(meta, "", "    ")
	c, _ := json.MarshalIndent(content, "", "    ")
	return m, c
}

func init() {
	newCmd.Flags().StringVar(&newParent, "parent", "", "folder to create the notebook in")
	newCmd.Flags().BoolVar(&newDark, "dark", false, "black pages (a PDF) for writing with light pens")
	newCmd.Flags().IntVar(&newDarkPages, "pages", 100, "page count for --dark")
	rootCmd.AddCommand(newCmd)
}
