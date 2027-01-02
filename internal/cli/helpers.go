package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"gopkg.in/yaml.v3"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

// isCobraUsage recognises cobra's own errors about the command line.
func isCobraUsage(err error) bool {
	message := err.Error()
	for _, marker := range []string{"unknown command", "unknown flag", "unknown shorthand flag", "flag needs an argument", "invalid argument", "accepts ", "requires at least", "requires at most", "required flag", "if any flags in the group"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// openBrowser asks the desktop to open a URL; failing is fine, the URL is
// printed as well.
func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

// isTerminal reports whether r is a terminal a person is typing into.
func isTerminal(r io.Reader) bool {
	file, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// confirm asks before something that cannot be undone. With --yes it does
// not ask; without a terminal to ask on it refuses instead of guessing.
func (a *app) confirm(cmd *cobra.Command, yes bool, question string) error {
	if yes {
		return nil
	}
	if !isTerminal(a.env.In) {
		return usagef("%s Pass --yes to confirm", question)
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s [y/N] ", question)
	answer, _ := bufio.NewReader(a.env.In).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return usagef("cancelled")
}

// readAll reads a value from standard input, for things that must not be on
// the command line (secrets) or do not fit there (message bodies).
func (a *app) readAll() (string, error) {
	if a.env.In == nil {
		return "", nil
	}
	raw, err := io.ReadAll(io.LimitReader(a.env.In, 8<<20))
	return string(raw), err
}

// when shortens an RFC 3339 time to minutes in UTC; anything else is shown
// as it came.
func when(value string) string {
	if value == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC().Format("2006-01-02 15:04")
		}
	}
	return value
}

// count prints a whole number that the API sends as a float.
func count(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// bytesize prints a size the way people read it.
func bytesize(value float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	i := 0
	for value >= 1024 && i < len(units)-1 {
		value /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f %s", value, units[i])
	}
	return fmt.Sprintf("%.1f %s", value, units[i])
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

// keyValues parses repeated --flag name=value pairs.
func keyValues(flag string, pairs []string) (map[string]string, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		name, value, found := strings.Cut(pair, "=")
		if !found || name == "" {
			return nil, usagef("--%s takes name=value, got %q", flag, pair)
		}
		out[name] = value
	}
	return out, nil
}

// exactlyOne checks that one and only one of two alternatives was given.
func exactlyOne(aName, a, bName, b string) error {
	if (a == "") == (b == "") {
		return usagef("give exactly one of --%s and --%s", aName, bName)
	}
	return nil
}

// sdk runs a command body with a client for the tenant in use.
func (a *app) sdk(run func(cmd *cobra.Command, api *platform.Client, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		api, err := a.client(false)
		if err != nil {
			return err
		}
		return run(cmd, api, args)
	}
}

// deleteCommand is a "delete <name>" that asks first. remove is the body,
// usually wrapped with sdk.
func (a *app) deleteCommand(use, short, question, done string, remove func(cmd *cobra.Command, args []string) error) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(strings.Count(use, "<")),
		RunE: func(cmd *cobra.Command, args []string) error {
			names := make([]any, len(args))
			for i, arg := range args {
				names[i] = arg
			}
			if err := a.confirm(cmd, yes, fmt.Sprintf(question, names...)); err != nil {
				return err
			}
			if err := remove(cmd, args); err != nil {
				return err
			}
			a.note(cmd, done, names...)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	return cmd
}

// deref reads an optional text of the API; absent is empty.
func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// notFoundf is the error for something the CLI looked up by name itself; it
// exits like a NOT_FOUND answer of the API.
func notFoundf(format string, args ...any) error {
	return &platform.Error{Errors: []platform.GraphQLError{{Message: fmt.Sprintf(format, args...), Extensions: map[string]any{"code": platform.CodeNotFound}}}}
}

// unavailable is the error for something the platform does not offer here.
// It exits like a NOT_CONFIGURED answer of the API, so that it does not look
// like an empty list.
func unavailable(message string) error {
	return &platform.Error{Errors: []platform.GraphQLError{{Message: message, Extensions: map[string]any{"code": platform.CodeNotConfigured}}}}
}

// pick finds the one item a person means: by its id, else by its name. A name
// several items share is refused instead of guessed.
func pick[T any](items []T, what, ref string, id, name func(T) string) (*T, error) {
	for i := range items {
		if id(items[i]) == ref {
			return &items[i], nil
		}
	}
	var found *T
	for i := range items {
		if name(items[i]) != ref {
			continue
		}
		if found != nil {
			return nil, usagef("several are called %s: give the id of the %s", ref, what)
		}
		found = &items[i]
	}
	if found == nil {
		return nil, notFoundf("The %s %s was not found", what, ref)
	}
	return found, nil
}

// whole parses a whole number that is not negative.
func whole(what, text string) (float64, error) {
	n, err := strconv.ParseInt(text, 10, 53)
	if err != nil || n < 0 {
		return 0, usagef("%s is a whole number, got %q", what, text)
	}
	return float64(n), nil
}

// positive checks the numbers that were given: the SDK leaves a zero out of
// the request, which would quietly mean the platform's default.
func positive(cmd *cobra.Command, flags ...string) error {
	for _, name := range flags {
		flag := cmd.Flags().Lookup(name)
		if flag.Changed && (flag.Value.String() == "0" || strings.HasPrefix(flag.Value.String(), "-")) {
			return usagef("--%s has to be more than 0", name)
		}
	}
	return nil
}

// changed reports whether any of the flags was given.
func changed(cmd *cobra.Command, flags ...string) bool {
	for _, name := range flags {
		if cmd.Flags().Changed(name) {
			return true
		}
	}
	return false
}

// changesNothing reports whether a command got none of its own flags; the
// global ones do not count.
func changesNothing(cmd *cobra.Command) bool {
	nothing := true
	cmd.LocalFlags().VisitAll(func(flag *pflag.Flag) { nothing = nothing && !flag.Changed })
	return nothing
}

// needs refuses flags that say nothing without another one.
func needs(cmd *cobra.Command, wanted string, flags ...string) error {
	for _, name := range flags {
		if cmd.Flags().Changed(name) && !cmd.Flags().Changed(wanted) {
			return usagef("--%s only applies with --%s", name, wanted)
		}
	}
	return nil
}

// oneOf reads a value that is one of a few words, in any case and with
// dashes for underscores, and returns it the way the API spells it.
func oneOf(what, value string, allowed ...string) (string, error) {
	spelled := strings.ToUpper(strings.ReplaceAll(value, "-", "_"))
	for _, word := range allowed {
		if spelled == word {
			return word, nil
		}
	}
	words := make([]string, len(allowed))
	for i, word := range allowed {
		words[i] = lower(word)
	}
	last := len(words) - 1
	return "", usagef("%s is %s or %s, got %q", what, strings.Join(words[:last], ", "), words[last], value)
}

// lower spells a word of the API the way the flags take it.
func lower(word string) string {
	return strings.ToLower(strings.ReplaceAll(word, "_", "-"))
}

// orImage is a list that replaces a container's command or arguments. A
// single empty value stands for the image's own.
func orImage(values []string) []string {
	if len(values) == 1 && values[0] == "" {
		return []string{}
	}
	return values
}

// readDocument reads a JSON or YAML file, or standard input for "-", into a
// value with JSON field names. A field it does not know is an error, so that
// a misspelled setting is not dropped without a word.
func (a *app) readDocument(flag, file string, into any) error {
	var raw []byte
	if file == "-" {
		text, err := a.readAll()
		if err != nil {
			return err
		}
		raw = []byte(text)
	} else {
		var err error
		if raw, err = os.ReadFile(file); err != nil {
			return usageError{err}
		}
	}
	var generic any
	if err := yaml.Unmarshal(raw, &generic); err != nil {
		return usagef("--%s: %w", flag, err)
	}
	asJSON, err := json.Marshal(generic)
	if err != nil {
		return usagef("--%s: %w", flag, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(asJSON))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return usagef("--%s: %w", flag, err)
	}
	return nil
}

// waitOptions is how a command with --wait waits.
func (a *app) waitOptions(timeout time.Duration) platform.WaitOptions {
	return platform.WaitOptions{Interval: a.env.PollInterval, Timeout: timeout}
}

// waitFlags adds --wait and --timeout to a command.
func waitFlags(cmd *cobra.Command, wait *bool, timeout *time.Duration, usage string, limit time.Duration) {
	cmd.Flags().BoolVar(wait, "wait", false, usage)
	cmd.Flags().DurationVar(timeout, "timeout", limit, "with --wait: how long to wait")
}

// waitForTask waits for a background task to finish.
func (a *app) waitForTask(ctx context.Context, client *platform.Client, task string, timeout time.Duration) error {
	interval := a.env.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	waiting, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := client.WaitForTask(waiting, task, interval)
	if errors.Is(err, platform.ErrTaskUnknown) {
		return fmt.Errorf("the platform no longer knows task %s, so whether it was done is not known: look at the instance before you run this again", task)
	}
	if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the platform is still working on it after %s (task %s)", timeout, task)
	}
	return err
}

// printTask prints the id of a background task a command did not wait for.
func (a *app) printTask(cmd *cobra.Command, task string) error {
	return a.print(cmd, output.View{Data: map[string]string{"task": task}, Fields: [][2]string{{"Task", task}}})
}
