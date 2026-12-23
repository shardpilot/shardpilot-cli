package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/shardpilot/shardpilot-cli/internal/standard"
)

const (
	envAnalyticsKey     = "SHARDPILOT_ANALYTICS_KEY"
	envAnalyticsURL     = "SHARDPILOT_ANALYTICS_URL"
	defaultAnalyticsURL = "https://app.shardpilot.com/api/analytics"
)

func runCheck(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("shardpilot check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var scope standard.Scope
	fs.StringVar(&scope.Workspace, "workspace", "", "key of your workspace (required)")
	fs.StringVar(&scope.App, "app", "", "key of the app (required)")
	fs.StringVar(&scope.Environment, "environment", "", "key of the environment, such as develop or production (required)")
	fs.StringVar(&scope.None, "none", "", "parts that the game does not have, divided by commas, such as purchases,accounts")
	base := fs.String("url", "", "address of the analytics API (default: $SHARDPILOT_ANALYTICS_URL, then "+defaultAnalyticsURL+")")
	timeout := fs.Duration("timeout", 30*time.Second, "timeout for the whole check")
	jsonOut := fs.Bool("json", false, "write the answer as JSON")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: shardpilot check --workspace <key> --app <key> --environment <key> [options]")
		fmt.Fprintln(stderr, "Says which of the ten things that are the same in every game arrive from yours, and what to repair.")
		fmt.Fprintln(stderr, "Set SHARDPILOT_ANALYTICS_KEY to an analytics read key from Integrations → Agent & keys.")
		fs.PrintDefaults()
		fmt.Fprintf(stderr, "exit codes: %d nothing to do, %d something to do or to answer, %d usage, %d refused, %d unavailable, %d not served\n", ExitOK, ExitOpen, ExitUsage, ExitRejected, ExitUnavailable, ExitNotServed)
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	usage := func(message string) int {
		fmt.Fprintln(stderr, "shardpilot check:", message)
		return ExitUsage
	}
	switch {
	case fs.NArg() != 0:
		return usage("takes flags only")
	case *timeout <= 0:
		return usage("--timeout must be positive")
	case scope.Workspace == "" || scope.App == "" || scope.Environment == "":
		return usage("--workspace, --app and --environment are required")
	}
	if *base == "" {
		*base = getenv(envAnalyticsURL)
	}
	if *base == "" {
		*base = defaultAnalyticsURL
	}
	origin, err := parseEndpointURL(*base)
	if err != nil {
		return usage(err.Error())
	}
	if origin.User != nil || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" {
		return usage("--url must have no credentials, query or fragment")
	}
	key := getenv(envAnalyticsKey)
	if key == "" || strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return usage(envAnalyticsKey + " must hold one analytics read key")
	}
	version := resolveVersion()
	identity, err := sdkIdentityForVersion(version)
	if err != nil {
		return usage(err.Error())
	}
	client := standard.Client{BaseURL: strings.TrimRight(*base, "/"), Key: key, HTTP: newHTTPClient(), UserAgent: "shardpilot-cli/" + version, SDKIdentity: identity}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	answer, raw, err := client.Check(ctx, scope)
	if err != nil {
		var status *standard.StatusError
		if !errors.As(err, &status) {
			fmt.Fprintln(stderr, "shardpilot check:", err)
			return ExitUnavailable
		}
		switch {
		case status.Status == http.StatusNotFound || status.Status >= 300 && status.Status < 400:
			fmt.Fprintf(stderr, "shardpilot check: %s does not serve %s (HTTP %d); check --url\n", origin.Host, status.Path, status.Status)
			return ExitNotServed
		case status.Status == http.StatusUnauthorized:
			fmt.Fprintf(stderr, "shardpilot check: the key in %s is not accepted\n", envAnalyticsKey)
			return ExitRejected
		case status.Status == http.StatusTooManyRequests || status.Status >= 500:
			fmt.Fprintln(stderr, "shardpilot check:", status)
			return ExitUnavailable
		}
		fmt.Fprintln(stderr, "shardpilot check:", status)
		return ExitRejected
	}
	if *jsonOut {
		_, err = fmt.Fprintf(stdout, "%s\n", raw)
	} else {
		_, err = io.WriteString(stdout, checkText(answer))
	}
	if err != nil {
		return usage("could not write the answer")
	}
	if slices.ContainsFunc(answer.Lines, func(line standard.Line) bool { return mark(line) == markToDo || mark(line) == markAsk }) {
		return ExitOpen
	}
	return ExitOK
}

const (
	markOK   = "ok"
	markNone = "none"
	markToDo = "TO DO"
	// markAsk stands before a line that only the studio can answer: nothing arrives, or no more than an event of the game's own that looks like it,
	// and not every game has such a thing.
	markAsk = "?"
)

// mark says how a line stands. A state that a later service adds is something to do.
func mark(line standard.Line) string {
	switch {
	case line.State == "not_applicable":
		return markNone
	case (line.State == "missing" || line.State == "own_name") && line.Optional && len(line.Problems) == 0:
		return markAsk
	case line.State != "arrived" || len(line.Problems) > 0:
		return markToDo
	}
	return markOK
}

// sends are the events that make a missing line arrive.
var sends = map[string]string{
	"game":         "start the SDK and pass on the player's answer about analytics",
	"progressions": "send progression_start and progression_end",
	"tutorial":     "send tutorial_start, tutorial_step_complete and tutorial_complete",
	"screens":      "send app.screen_view",
	"features":     "send app.feature_used",
	"resources":    "send economy_tx",
	"ads":          "send ad_impression_revenue",
	"purchases":    "send purchase from your server, or connect your store",
	"crashes":      "turn on crash reporting and send one test report",
	"accounts":     "send account_created from your server",
}

// ownText says of an event of the game's own what to do if it is the line. For a question it names the other way out as well.
func ownText(part string, own standard.Own, asked bool) string {
	switch {
	case !asked:
		return fmt.Sprintf("%s looks like this: send %s instead", own.Event, own.Instead)
	case part == "purchases":
		return fmt.Sprintf("%s may be a sale. If players pay real money for it, send %s from your server. If not, name purchases in --none", own.Event, own.Instead)
	}
	return fmt.Sprintf("%s looks like this. If it is, send %s instead. If not, name %s in --none", own.Event, own.Instead, part)
}

// checkText is the answer for a person and for an agent: what to do comes first. An age is counted from the clock of the service.
func checkText(answer standard.Answer) string {
	now, err := time.Parse(time.RFC3339, answer.GeneratedAt)
	if err != nil {
		now = time.Now()
	}
	text, counts := map[string]*strings.Builder{markToDo: {}, markAsk: {}, markOK: {}}, map[string]int{}
	text[markNone] = text[markOK]
	for _, line := range answer.Lines {
		stands := mark(line)
		counts[stands]++
		var problems []string
		for _, p := range line.Problems {
			problems = append(problems, problemText(p))
		}
		for _, own := range line.OwnNames {
			problems = append(problems, ownText(line.Part, own, stands == markAsk))
		}
		if line.State == "missing" && len(problems) == 0 {
			problems = append(problems, "missing: "+cmp.Or(sends[line.Part], "see the guide"))
		}
		switch stands {
		case markNone:
			problems = []string{"not in this game"}
		case markOK:
			arrived := "arrived"
			if at, err := time.Parse(time.RFC3339, line.LastAt); err == nil {
				arrived = "last arrival " + ago(now.Sub(at))
			}
			problems = append([]string{arrived}, problems...)
		}
		if len(problems) == 0 {
			problems = []string{"stands as " + strconv.Quote(line.State) + ": update this command"}
		}
		to := text[stands]
		for i, problem := range problems {
			if i > 0 {
				stands, line.Part = "", ""
			}
			fmt.Fprintf(to, "  %-6s %-13s %s\n", stands, line.Part, problem)
		}
	}
	var head []string
	if n := counts[markToDo]; n > 0 {
		head = append(head, fmt.Sprintf("To do: %d of %d lines.", n, len(answer.Lines)))
	}
	if n := counts[markAsk]; n > 0 {
		head = append(head, fmt.Sprintf("To answer: %d of %d lines.", n, len(answer.Lines)))
		text[markAsk].WriteString("Does your game have the lines with \"?\"? Send them, or name them in --none.\n")
	}
	if len(head) == 0 {
		head = []string{"Nothing to do."}
	}
	return strings.Join(head, " ") + "\n" + text[markToDo].String() + text[markAsk].String() + text[markOK].String()
}

func problemText(p standard.Problem) string {
	switch p.What {
	case "refused":
		text := p.Event + " is refused"
		if p.Field != "" {
			text += " because of " + p.Field
		}
		return fmt.Sprintf("%s (%s, %d in 24 hours)", text, p.Reason, p.Times)
	case "field_missing":
		return p.Event + " arrives without " + p.Field
	case "no_start", "no_end", "no_steps":
		return p.Event + " has not arrived"
	}
	return p.What + " " + p.Event
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}
