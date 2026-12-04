// Command nichegraph is the desktop app that runs on the person's machine (issue #6): it opens the local database,
// creating and migrating it when needed, and shows the app in a Wails window. The window calls internal/app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/icons"

	"github.com/AnhTuan2111/nichegraph/internal/app"
	"github.com/AnhTuan2111/nichegraph/internal/keyring"
	"github.com/AnhTuan2111/nichegraph/internal/rerank"
	"github.com/AnhTuan2111/nichegraph/internal/source/voz"
	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/web"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		slog.Error("nichegraph stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("nichegraph", flag.ContinueOnError)
	dbPath := flags.String("db", "", "path of the SQLite database (default nichegraph/nichegraph.db in the user's "+
		"configuration directory)")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil // -h printed the usage; asking for help is not a failure.
		}

		return fmt.Errorf("reading the command line: %w", err)
	}

	// The default is looked up only when -db is absent, so a named file works even without a configuration directory.
	if *dbPath == "" {
		defaultPath, err := store.DefaultPath()
		if err != nil {
			return err
		}

		*dbPath = defaultPath
	}

	path, err := filepath.Abs(*dbPath)
	if err != nil {
		return fmt.Errorf("resolving the database path: %w", err)
	}

	st, err := store.Open(ctx, path)
	if err != nil {
		return err
	}

	defer func() { _ = st.Close() }()

	slog.Info("database ready", slog.String("path", path))

	return serve(ctx, st)
}

// sourceTimeout bounds one request to Voz, a sitemap part of about 2 MB on the wire included; its client retries a
// failed request itself.
const sourceTimeout = time.Minute

// userAgent names the program to Voz, as forum-dl names itself (forum_dl/options.py): "NicheGraph/" and the version
// Go recorded when it built the binary.
func userAgent() string {
	version := "(devel)"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		version = info.Main.Version
	}

	return "NicheGraph/" + version
}

// serve runs the Wails application until it quits.
func serve(ctx context.Context, st *store.Store) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wailsApp *application.App

	emit := func(name string, data any) { wailsApp.Event.Emit(name, data) }
	source := voz.New(&http.Client{Timeout: sourceTimeout}, voz.DefaultBaseURL, userAgent())
	runs := app.NewRuns(ctx, st, source, emit, keyring.System{})

	// The model that keeps the posts answering the question, and llama.cpp to run it, are downloaded on first use into
	// the user's cache folder, as QMD keeps its models in ~/.cache/qmd/models (issue #58).
	if cache, err := os.UserCacheDir(); err == nil {
		local := rerank.New(ctx, filepath.Join(cache, "nichegraph", "models"), &http.Client{})
		defer local.Close()

		runs.Scorer = local
	} else {
		slog.Warn("no cache folder: every post goes to the extraction", slog.Any("error", err))
	}

	var window *application.WebviewWindow

	wailsApp = application.New(application.Options{
		Name:        "NicheGraph",
		Description: "Answers a question with what people wrote on Voz, as a graph",
		Services:    []application.Service{application.NewService(app.NewService(st, runs))},
		Assets:      application.AssetOptions{Handler: assets()},
		// One instance (Wails' single-instance example): a second launch brings the open window forward.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.github.anhtuan2111.nichegraph",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if window != nil {
					window.Show()
					window.Restore()
					window.Focus()
				}
			},
		},
		Windows: application.WindowsOptions{DisableQuitOnLastWindowClosed: true},
		Linux:   application.LinuxOptions{DisableQuitOnLastWindowClosed: true},
	})

	// Only now is this the one instance: a second launch has exited inside application.New, so it never marks the
	// first one's Runs as interrupted (CodeRabbit on #15).
	if err := runs.Recover(ctx); err != nil {
		return err
	}

	// No system title bar: the window looks like the app in a browser, and the front end draws the minimize, maximize
	// and close buttons and a strip to drag the window by (issue #31; Wails' examples/frameless).
	window = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "NicheGraph", Width: 1280, Height: 800, MinWidth: 960, MinHeight: 600, URL: "/", Frameless: true,
	})

	// Closing the window while a Run is going keeps the app in the tray until the Run ends (issue #6); otherwise it
	// quits.
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if runs.Going() == 0 {
			wailsApp.Quit()

			return
		}

		window.Hide()
		e.Cancel()

		// The last Run may have ended between the count and the hide, before OnEmpty could see a hidden window.
		if runs.Going() == 0 {
			wailsApp.Quit()
		}
	})

	runs.OnEmpty(func() {
		if !window.IsVisible() {
			wailsApp.Quit()
		}
	})

	show := func() {
		window.Show()
		window.Focus()
	}

	menu := application.NewMenu()
	menu.Add("NicheGraph").OnClick(func(*application.Context) { show() })
	menu.Add("Quit").OnClick(func(*application.Context) { wailsApp.Quit() })

	tray := wailsApp.SystemTray.New()
	tray.SetIcon(icons.SystrayLight)
	tray.SetTooltip("NicheGraph")
	tray.SetMenu(menu)
	tray.OnClick(show)

	runErr := wailsApp.Run()

	// The window's loop has ended, so nothing may call Wails any more: a Run ending now must not ask whether the window
	// is visible or quit the app, which would wait forever on the loop (CodeRabbit on #15).
	runs.OnEmpty(nil)

	// Quitting cancels the Runs going; each records itself as failed before the database closes.
	cancel()
	runs.Wait()

	if runErr != nil {
		return fmt.Errorf("running the app: %w", runErr)
	}

	return nil
}

// assets serves the embedded front end, or a placeholder page while the front end is not built (issue #14 comes
// before the screens).
func assets() http.Handler {
	dist := web.Dist()
	if _, err := fs.Stat(dist, "index.html"); err == nil {
		return application.AssetFileServerFS(dist)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(placeholder))
	})
}

const placeholder = `<!doctype html><html lang="en"><meta charset="utf-8"><title>NicheGraph</title>
<body style="background:#0b0b0f;color:#e7e7ea;font:16px system-ui;display:grid;place-items:center;height:100vh">
<p>NicheGraph: the front end is not built. Run <code>pnpm build</code> in <code>web/</code>.</p></body></html>`
