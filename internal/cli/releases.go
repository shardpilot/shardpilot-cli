package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/shardpilot/shardpilot-cli/internal/releases"
)

const (
	envReleaseKey     = "SHARDPILOT_RELEASES_KEY"
	envReleaseURL     = "SHARDPILOT_RELEASES_URL"
	defaultReleaseURL = "https://app.shardpilot.com"
)

func runReleaseRegister(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("shardpilot releases register", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var input releases.Registration
	fs.StringVar(&input.Version, "version", "", "release version (required)")
	fs.StringVar(&input.BuildID, "build-id", "", "build identifier (required)")
	fs.StringVar(&input.Platform, "platform", "", "release platform (required)")
	fs.StringVar(&input.Track, "track", "", "release track (required)")
	fs.StringVar(&input.CommitFrom, "commit-from", "", "optional start of the commit range")
	fs.StringVar(&input.CommitTo, "commit-to", "", "optional end of the commit range")
	base := fs.String("url", "", "API origin (default: $SHARDPILOT_RELEASES_URL, then https://app.shardpilot.com)")
	timeout := fs.Duration("timeout", 30*time.Second, "timeout for the whole registration including retries")
	jsonOut := fs.Bool("json", false, "write the release receipt as JSON")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: shardpilot releases register --version <version> --build-id <id> --platform <platform> --track <track> [options]")
		fmt.Fprintln(stderr, "Set SHARDPILOT_RELEASES_KEY to a CI API key with the sole releases:write scope.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	usage := func(message string) int {
		fmt.Fprintln(stderr, "shardpilot releases register:", message)
		return ExitUsage
	}
	if fs.NArg() != 0 {
		return usage("takes flags only")
	}
	if *timeout <= 0 {
		return usage("--timeout must be positive")
	}
	if *base == "" {
		*base = getenv(envReleaseURL)
	}
	if *base == "" {
		*base = defaultReleaseURL
	}
	origin, err := parseEndpointURL(*base)
	if err != nil {
		return usage(err.Error())
	}
	if origin.User != nil || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" || (origin.EscapedPath() != "" && origin.EscapedPath() != "/") {
		return usage("--url must be an origin without credentials, a path, query or fragment")
	}
	key := getenv(envReleaseKey)
	if key == "" {
		return usage(envReleaseKey + " is required and must be supplied through the environment")
	}
	if strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return usage(envReleaseKey + " must contain a single bearer key")
	}
	version := resolveVersion()
	identity, err := sdkIdentityForVersion(version)
	if err != nil {
		return usage(err.Error())
	}
	client := releases.Client{
		BaseURL: origin.Scheme + "://" + origin.Host, Key: key, HTTP: newHTTPClient(),
		UserAgent: "shardpilot-cli/" + version, SDKIdentity: identity,
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	receipt, err := client.Register(ctx, input)
	if err != nil {
		var local *releases.InputError
		if errors.As(err, &local) {
			return usage(local.Error())
		}
		var status *releases.StatusError
		if errors.As(err, &status) {
			if status.Status == http.StatusNotFound || (status.Status >= 300 && status.Status < 400) {
				fmt.Fprintf(stderr, "shardpilot releases register: %s does not serve POST %s (HTTP %d); check the API origin and registration availability\n", origin.Host, releases.Path, status.Status)
				return ExitNotServed
			}
			if status.Status >= 400 && status.Status < 500 {
				fmt.Fprintln(stderr, "shardpilot releases register:", status)
				return ExitRejected
			}
		}
		fmt.Fprintln(stderr, "shardpilot releases register:", err)
		return ExitUnavailable
	}
	if *jsonOut {
		err = json.NewEncoder(stdout).Encode(receipt)
	} else {
		_, err = fmt.Fprintf(stdout, "change_id=%s application_event_id=%s\n", receipt.ChangeID, receipt.ApplicationEventID)
	}
	if err != nil {
		return usage("could not write the release receipt")
	}
	return ExitOK
}
