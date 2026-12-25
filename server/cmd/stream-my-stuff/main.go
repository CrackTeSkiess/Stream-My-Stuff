// Commande stream-my-stuff : serveur de musique personnel.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/auth"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/httpapi"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/library"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/media"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/store"
	"github.com/CrackTeSkiess/Stream-My-Stuff/server/internal/webui"
)

const usage = `Utilisation :
  stream-my-stuff serve -library DOSSIER [options]   démarre le serveur
  stream-my-stuff adduser [-admin] [-data DOSSIER] NOM   crée un compte

Ajouter -h après une commande pour voir ses options.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch {
	case len(os.Args) > 1 && os.Args[1] == "serve":
		err = serve(ctx, os.Args[2:])
	case len(os.Args) > 1 && os.Args[1] == "adduser":
		err = addUser(ctx, os.Args[2:])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Erreur :", err)
		os.Exit(1)
	}
}

func openStore(dataDir string) (*store.Store, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return nil, err
	}
	return store.Open(filepath.Join(dataDir, "music.db"))
}

func serve(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fl.String("addr", "127.0.0.1:8080", "adresse d'écoute ; :8080 pour accepter le réseau local")
	data := fl.String("data", "data", "dossier de la base et du cache")
	root := fl.String("library", "", "dossier de la musique (obligatoire)")
	cacheGB := fl.Float64("cache-gb", 20, "taille maximale du cache de conversion, en Go")
	parallel := fl.Int("transcodes", 2, "nombre de conversions simultanées")
	complexity := fl.Int("opus-complexity", 10, "effort d'encodage Opus, de 0 (rapide) à 10 (meilleur son)")
	fl.Parse(args)
	if *root == "" {
		return errors.New("l'option -library est obligatoire")
	}
	if *cacheGB < 0 || *parallel < 1 || *complexity < 0 || *complexity > 10 {
		return errors.New("valeur hors limites pour -cache-gb, -transcodes ou -opus-complexity")
	}
	libraryRoot, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("%s est introuvable, installer le paquet ffmpeg", tool)
		}
	}

	st, err := openStore(*data)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.DeleteIdleSessions(ctx, httpapi.SessionIdle); err != nil {
		return err
	}
	if users, err := st.Users(ctx); err != nil {
		return err
	} else if len(users) == 0 {
		slog.Warn("aucun compte : en créer un avec « stream-my-stuff adduser -admin NOM »")
	}
	transcoder, err := media.NewTranscoder(media.Config{
		Dir: filepath.Join(*data, "cache"), MaxBytes: int64(*cacheGB * 1e9), Parallel: *parallel, Complexity: *complexity,
	})
	if err != nil {
		return err
	}
	defer transcoder.Close()

	covers, err := media.NewCovers(filepath.Join(*data, "covers"))
	if err != nil {
		return err
	}
	manager, err := library.NewManager(ctx, libraryRoot, st)
	if err != nil {
		return err
	}

	scanner := library.NewScanner(libraryRoot, st)
	scan, err := scanner.Begin()
	if err != nil {
		return err
	}
	go scan(ctx)

	api := &httpapi.API{
		Store: st, Scanner: scanner, Manager: manager, Transcoder: transcoder, Covers: covers,
		LibraryRoot: libraryRoot, Background: ctx,
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", api.Handler())
	mux.Handle("/", webui.Handler())
	srv := &http.Server{
		Addr: *addr, Handler: mux,
		// Ni WriteTimeout ni ReadTimeout : une écoute peut durer des heures, et
		// tous deux finiraient par la couper.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("serveur démarré", "adresse", *addr, "bibliothèque", libraryRoot)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("arrêt du serveur")
	grace, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if srv.Shutdown(grace) != nil {
		srv.Close() // des écoutes sont en cours : on les coupe
	}
	return nil
}

func addUser(ctx context.Context, args []string) error {
	fl := flag.NewFlagSet("adduser", flag.ExitOnError)
	data := fl.String("data", "data", "dossier de la base")
	admin := fl.Bool("admin", false, "donne les droits d'administration")
	fl.Parse(args)
	name := strings.TrimSpace(fl.Arg(0))
	if fl.NArg() != 1 || name == "" {
		return errors.New("indiquer un seul nom, après les options")
	}
	password, err := readPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(ctx, password)
	if err != nil {
		return err
	}
	st, err := openStore(*data)
	if err != nil {
		return err
	}
	defer st.Close()
	if _, err := st.CreateUser(ctx, name, hash, *admin); err != nil {
		return fmt.Errorf("compte « %s » : %w", name, err)
	}
	fmt.Printf("Compte « %s » créé.\n", name)
	return nil
}

// readPassword lit le mot de passe sans l'afficher, ou depuis un tube.
func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && err != io.EOF {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	ask := func(prompt string) (string, error) {
		fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	first, err := ask("Mot de passe : ")
	if err != nil {
		return "", err
	}
	second, err := ask("Encore une fois : ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("les deux saisies diffèrent")
	}
	return first, nil
}
