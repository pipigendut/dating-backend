// Command storage-cors lets the web app use the media buckets: it sets each
// bucket's CORS rules to the origins in ALLOWED_ORIGINS, so browsers may send
// files to signed upload URLs and read signed files. Phones need no CORS.
//
//	go run ./cmd/storage-cors                 show current and wanted rules
//	go run ./cmd/storage-cors -apply          write them
//	go run ./cmd/storage-cors -storage oracle only that storage
//
// Run it again after changing ALLOWED_ORIGINS or adding a storage. The keys
// in .env must be allowed to change the bucket's settings.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/origins"
	"github.com/pipigendut/dating-backend/internal/providers/storage"
)

var logger = logging.Component("storage")

func main() {
	apply := flag.Bool("apply", false, "write the rules (without it, only show them)")
	only := flag.String("storage", "", "only this storage: s3, gcs or oracle (default: every configured one)")
	flag.Parse()

	if err := godotenv.Load(); err != nil {
		logger.Warn("no .env file found, using system environment variables")
	}

	list := origins.List()
	if len(list) == 0 {
		logging.Fatal("allowed origins empty: list the web app's origins, e.g. https://app.example.com,http://localhost:8081", "setting", origins.Env)
	}

	registry, err := storage.LoadFromEnv(os.Getenv)
	if err != nil {
		logging.Fatal("storage configuration invalid", "error", err)
	}
	names := registry.Names()
	if *only != "" {
		names = []string{*only}
	}
	if len(names) == 0 {
		logging.Fatal("no storage configured: set S3_BUCKET, GCS_BUCKET or ORACLE_BUCKET")
	}

	rule := storage.WebAppRule(list)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	failed := false
	for _, name := range names {
		if err := run(ctx, registry, name, rule, *apply); err != nil {
			logger.Error("storage cors failed", "storage", name, "error", err)
			failed = true
		}
	}
	if !*apply {
		fmt.Println("\nNothing written. Run with -apply to replace the rules above with the wanted rule.")
	}
	if failed {
		os.Exit(1)
	}
}

func run(ctx context.Context, registry *storage.Registry, name string, rule storage.CORSRule, apply bool) error {
	s, err := registry.Get(name)
	if err != nil {
		return err
	}
	access, ok := s.Driver.(storage.BrowserAccess)
	if !ok {
		return fmt.Errorf("its driver cannot set CORS; set it in the provider's console")
	}

	fmt.Printf("\nStorage %q (bucket %s)\n", name, s.Bucket)
	current, err := access.CORS(ctx)
	if err != nil {
		return fmt.Errorf("%w (if the provider does not offer CORS through its S3 API, set it in its console)", err)
	}
	printRules("Current", current)
	printRules("Wanted", []storage.CORSRule{rule})
	if !apply {
		return nil
	}

	if err := access.SetCORS(ctx, []storage.CORSRule{rule}); err != nil {
		return fmt.Errorf("%w (if the provider does not offer CORS through its S3 API, set it in its console)", err)
	}
	written, err := access.CORS(ctx)
	if err != nil {
		return err
	}
	printRules("Now", written)
	return nil
}

func printRules(title string, rules []storage.CORSRule) {
	if len(rules) == 0 {
		fmt.Printf("  %s: none\n", title)
		return
	}
	fmt.Printf("  %s:\n", title)
	for _, r := range rules {
		fmt.Printf("    origins %s\n    methods %s, headers %s, max age %s\n",
			strings.Join(r.Origins, ", "), strings.Join(r.Methods, ", "), strings.Join(r.Headers, ", "), r.MaxAge)
	}
}
