package tools

import "clicky/internal/llm"

// Compile-time checks: every tool satisfies llm.Tool.
var (
	_ llm.Tool = listDir{}
	_ llm.Tool = grep{}
	_ llm.Tool = writeFile{}
	_ llm.Tool = move{}
	_ llm.Tool = deleteFile{}
)

// Root is the absolute, link-free folder every tool works in.
func (w *workspace) Root() string { return w.root }

// Options are the gates clicky needs because it writes files. TipTour has
// none of these: a click is less dangerous than a write. All are off by
// default, so the zero value is "read and create, never overwrite or delete".
type Options struct {
	// ReadOnly drops every write tool. The model only sees list_dir,
	// read_file and grep.
	ReadOnly bool

	// AllowOverwrite lets write_file replace an existing file.
	AllowOverwrite bool

	// AllowDelete adds the delete tool. Without it the model can't pick
	// delete because it isn't in the list.
	AllowDelete bool

	// DryRun: write tools check the path and the gates, then return
	// "dry run: would ..." without touching the disk. Their IsReadOnly()
	// turns true so the executor doesn't expect a change.
	DryRun bool
}

// New builds the workspace ONCE and gives it to every tool. It returns the
// resolved root too: pass it to the observer and the signer, so all three
// agree on the folder (otherwise the model sees one folder and acts on
// another).
//
//	root, list, err := tools.New(".", tools.Options{})
//	agent.Agent{
//	    Tools:    list,
//	    Observer: agent.FolderObserver{Root: root},
//	    Signer:   agent.FolderSigner{Root: root},
//	}
func New(root string, opts Options) (string, []llm.Tool, error) {
	ws, err := newWorkspace(root)
	if err != nil {
		return "", nil, err
	}

	// Read tools first, then write tools: the order the model sees them.
	list := []llm.Tool{
		listDir{workspace: ws},
		readFile{workspace: ws},
		grep{workspace: ws},
	}
	if opts.ReadOnly {
		return ws.Root(), list, nil
	}

	list = append(list,
		writeFile{workspace: ws, opts: opts},
		move{workspace: ws, opts: opts},
	)
	if opts.AllowDelete {
		list = append(list, deleteFile{workspace: ws, opts: opts})
	}
	return ws.Root(), list, nil
}
