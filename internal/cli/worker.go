package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/theorigamicorporation/rso-cli/internal/output"
	"github.com/theorigamicorporation/rsodev-go/platform"
)

var workerColumns = []string{"NAME", "STATUS", "REPLICAS", "IMAGE", "RESTARTS", "CREATED"}

func workerStatus(w platform.Worker) string {
	if w.Deleting {
		return "DELETING"
	}
	return w.Status
}

func workerRow(w platform.Worker) []string {
	return []string{w.Name, workerStatus(w), fmt.Sprintf("%d/%d", w.ReadyReplicas, w.Replicas), w.Image, strconv.Itoa(w.Restarts), when(w.CreatedAt)}
}

func workerView(w *platform.Worker) output.View {
	env := make([]string, 0, len(w.Env))
	for _, e := range w.Env {
		if e.SecretName != "" {
			env = append(env, e.Name+" (secret "+e.SecretName+"/"+e.SecretKey+")")
		} else {
			env = append(env, e.Name)
		}
	}
	health := "none"
	if h := w.HealthCheck; h != nil {
		health = fmt.Sprintf("%s (every %d s, timeout %d s, restarted after %d failures, first after %d s)",
			strings.Join(h.Command, " "), h.IntervalSeconds, h.TimeoutSeconds, h.FailureThreshold, h.StartDelaySeconds)
	}
	fields := [][2]string{
		{"Name", w.Name}, {"Status", workerStatus(*w)}, {"Image", w.Image},
		{"Command", strings.Join(w.Command, " ")}, {"Args", strings.Join(w.Args, " ")},
		{"Environment", strings.Join(env, ", ")}, {"Pull secrets", strings.Join(w.ImagePullSecrets, ", ")},
		{"CPU", count(w.CPU)}, {"Memory", strconv.Itoa(w.MemoryMB) + " MB"},
		{"Replicas", fmt.Sprintf("%d of %d run", w.ReadyReplicas, w.Replicas)}, {"Health check", health},
		{"Restarts", strconv.Itoa(w.Restarts)}, {"Created", when(w.CreatedAt)},
	}
	for _, p := range w.Problems {
		text := p.Message
		if p.ExitCode != nil {
			text += fmt.Sprintf(" (exit code %d)", *p.ExitCode)
		}
		fields = append(fields, [2]string{"Problem", p.Reason + ": " + text})
	}
	return output.View{Data: w, Fields: fields}
}

// workerFlags are the flags create and update share.
type workerFlags struct {
	image                             string
	cpu                               float64
	memory, replicas                  int
	command, args, env                []string
	secretEnv, unsetEnv, pullSecrets  []string
	healthCommand                     []string
	interval, timeout, failures, wait int
	noHealthCheck, paused             bool
}

var workerHealthFlags = []string{"health-interval", "health-timeout", "health-failures", "health-start-delay"}

func (f *workerFlags) register(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVar(&f.image, "image", "", "container image to run")
	flags.Float64Var(&f.cpu, "cpu", 0.25, "CPU of each replica, in cores")
	flags.IntVar(&f.memory, "memory", 256, "memory of each replica, in MB")
	flags.IntVar(&f.replicas, "replicas", 1, "how many replicas run at the same time")
	flags.StringArrayVar(&f.command, "command", nil, "override the image's entrypoint (repeat per word)")
	flags.StringArrayVar(&f.args, "arg", nil, "argument for the container (repeatable)")
	flags.StringArrayVar(&f.env, "env", nil, "environment variable, NAME=value (repeatable)")
	flags.StringArrayVar(&f.secretEnv, "secret-env", nil, "environment variable from a secret, NAME=secret/key (repeatable)")
	flags.StringArrayVar(&f.pullSecrets, "pull-secret", nil, "image pull secret (repeatable)")
	flags.StringArrayVar(&f.healthCommand, "health-command", nil, "command that says whether a replica is healthy, run in it without a shell (repeat per word)")
	flags.IntVar(&f.interval, "health-interval", 0, "seconds between two health checks (default: the platform's)")
	flags.IntVar(&f.timeout, "health-timeout", 0, "seconds a health check may take (default: the platform's)")
	flags.IntVar(&f.failures, "health-failures", 0, "failures in a row before a restart (default: the platform's)")
	flags.IntVar(&f.wait, "health-start-delay", 0, "seconds after the start before the first health check (default: the platform's)")
}

// setEnv puts the variables that were given on top of those there are.
func (f *workerFlags) setEnv(env []platform.WorkerEnv) ([]platform.WorkerEnv, error) {
	out := append([]platform.WorkerEnv(nil), env...)
	for _, name := range f.unsetEnv {
		kept := out[:0]
		for _, e := range out {
			if e.Name != name {
				kept = append(kept, e)
			}
		}
		if len(kept) == len(out) {
			return nil, usagef("the worker has no environment variable %s", name)
		}
		out = kept
	}
	set := func(variable platform.WorkerEnv) {
		for i := range out {
			if out[i].Name == variable.Name {
				out[i] = variable
				return
			}
		}
		out = append(out, variable)
	}
	for _, pair := range f.env {
		name, value, found := strings.Cut(pair, "=")
		if !found || name == "" {
			return nil, usagef("--env takes NAME=value, got %q", pair)
		}
		set(platform.WorkerEnv{Name: name, Value: &value})
	}
	for _, pair := range f.secretEnv {
		name, ref, found := strings.Cut(pair, "=")
		secret, key, ok := strings.Cut(ref, "/")
		if !found || !ok || name == "" || secret == "" || key == "" {
			return nil, usagef("--secret-env takes NAME=secret/key, got %q", pair)
		}
		set(platform.WorkerEnv{Name: name, SecretName: secret, SecretKey: key})
	}
	return out, nil
}

// setHealthCheck puts the health settings that were given on top of the
// check there is.
func (f *workerFlags) setHealthCheck(cmd *cobra.Command, input *platform.WorkerInput) error {
	if f.noHealthCheck {
		if changed(cmd, append(workerHealthFlags, "health-command")...) {
			return usagef("--no-health-check goes with no other health setting")
		}
		input.HealthCheck = nil
		return nil
	}
	if cmd.Flags().Changed("health-command") {
		if input.HealthCheck == nil {
			input.HealthCheck = &platform.WorkerHealthCheckInput{}
		}
		input.HealthCheck.Command = f.healthCommand
	}
	if input.HealthCheck == nil {
		if changed(cmd, workerHealthFlags...) {
			return usagef("the health settings need --health-command")
		}
		return nil
	}
	if err := positive(cmd, "health-interval", "health-timeout", "health-failures"); err != nil {
		return err
	}
	for flag, setting := range map[string]struct {
		given *int
		into  **int
	}{
		"health-interval": {&f.interval, &input.HealthCheck.IntervalSeconds}, "health-timeout": {&f.timeout, &input.HealthCheck.TimeoutSeconds},
		"health-failures": {&f.failures, &input.HealthCheck.FailureThreshold}, "health-start-delay": {&f.wait, &input.HealthCheck.StartDelaySeconds},
	} {
		if cmd.Flags().Changed(flag) {
			*setting.into = setting.given
		}
	}
	return nil
}

// apply puts the flags that were given on top of a definition.
func (f *workerFlags) apply(cmd *cobra.Command, input *platform.WorkerInput, creating bool) error {
	given := func(name string) bool { return creating || cmd.Flags().Changed(name) }
	if given("image") {
		if f.image == "" {
			return usagef("--image is required")
		}
		input.Image = f.image
	}
	if given("cpu") {
		input.CPU = f.cpu
	}
	if given("memory") {
		input.MemoryMB = f.memory
	}
	if given("replicas") {
		if f.replicas < 1 {
			return usagef(`--replicas is at least 1: "rso worker pause" runs none`)
		}
		input.Replicas = &f.replicas
	}
	if cmd.Flags().Changed("command") {
		input.Command = orImage(f.command)
	}
	if cmd.Flags().Changed("arg") {
		input.Args = orImage(f.args)
	}
	if cmd.Flags().Changed("pull-secret") {
		input.ImagePullSecrets = orImage(f.pullSecrets)
	}
	env, err := f.setEnv(input.Env)
	if err != nil {
		return err
	}
	input.Env = env
	return f.setHealthCheck(cmd, input)
}

// workerDefinition is the definition a worker has. An update replaces the
// whole of it, so it starts from here.
func workerDefinition(w *platform.Worker) platform.WorkerInput {
	input := platform.WorkerInput{
		Name: w.Name, Image: w.Image, Command: w.Command, Args: w.Args, Env: w.Env, ImagePullSecrets: w.ImagePullSecrets,
		// Paused is left out: that keeps it as it is, also when it changes
		// while this command runs.
		CPU: w.CPU, MemoryMB: w.MemoryMB, Replicas: &w.Replicas,
	}
	if h := w.HealthCheck; h != nil {
		input.HealthCheck = &platform.WorkerHealthCheckInput{Command: h.Command, IntervalSeconds: &h.IntervalSeconds, TimeoutSeconds: &h.TimeoutSeconds,
			FailureThreshold: &h.FailureThreshold, StartDelaySeconds: &h.StartDelaySeconds}
	}
	return input
}

func (a *app) workerCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "worker", Aliases: []string{"workers"}, Short: "Run containers all the time, for work that is not a request",
		Long: `A worker runs a container all the time and serves no requests: it takes
messages from a queue or works through a backlog. What serves requests is an
app ("rso app"), and what runs at set times a scheduled job ("rso job").`}

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List workers",
		Args:  cobra.NoArgs,
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, _ []string) error {
			workers, err := client.ListWorkers(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([][]string, 0, len(workers))
			for _, w := range workers {
				rows = append(rows, workerRow(w))
			}
			return a.print(cmd, output.View{Data: workers, Columns: workerColumns, Rows: rows, Empty: "No workers yet."})
		}),
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "get <worker>",
		Short: "Show a worker, and what is wrong with it",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			w, err := client.GetWorker(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return a.print(cmd, workerView(w))
		}),
	})

	var createFlags workerFlags
	create := &cobra.Command{
		Use:   "create <worker> --image <image>",
		Short: "Create a worker and start it",
		Long: `Create a worker and start it, or with --paused only store it.

  rso worker create mails --image registry.example.com/acme/mails:1.4 \
    --replicas 2 --secret-env AMQP_URL=queue/uri

Write it so that handling the same message twice does no harm: even a single
replica can overlap with its successor for a moment.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			input := platform.WorkerInput{Name: args[0]}
			if err := createFlags.apply(cmd, &input, true); err != nil {
				return err
			}
			if createFlags.paused {
				input.Paused = &createFlags.paused
			}
			client, err := a.client(false)
			if err != nil {
				return err
			}
			w, err := client.CreateWorker(cmd.Context(), input)
			if err != nil {
				return err
			}
			return a.print(cmd, workerView(w))
		},
	}
	createFlags.register(create)
	create.Flags().BoolVar(&createFlags.paused, "paused", false, "run no replica until the worker is resumed")
	cmd.AddCommand(create)

	var updateFlags workerFlags
	update := &cobra.Command{
		Use:   "update <worker>",
		Short: "Change a worker; what is not given stays as it is",
		Long: `Change a worker; what is not given stays as it is. --env and --secret-env set
single variables and keep the others, --unset-env removes one. --arg,
--command and --pull-secret replace what there is; a single empty value
removes it.

The replicas are replaced: a single one is stopped before its successor
starts. A paused worker stays paused. While a worker has access to buckets
without a key ("rso bucket access"), a restart keeps the exact image it runs;
an update looks its tag up again.`,
		Args: cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			if changesNothing(cmd) {
				return usagef(`nothing to change: see "rso worker update --help"`)
			}
			current, err := client.GetWorker(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			input := workerDefinition(current)
			if err := updateFlags.apply(cmd, &input, false); err != nil {
				return err
			}
			w, err := client.UpdateWorker(cmd.Context(), input)
			if err != nil {
				return err
			}
			return a.print(cmd, workerView(w))
		}),
	}
	updateFlags.register(update)
	update.Flags().StringArrayVar(&updateFlags.unsetEnv, "unset-env", nil, "remove an environment variable (repeatable)")
	update.Flags().BoolVar(&updateFlags.noHealthCheck, "no-health-check", false, "remove the health check")
	cmd.AddCommand(update)

	action := func(use, short string, act func(cmd *cobra.Command, client *platform.Client, name string) (*platform.Worker, error)) *cobra.Command {
		return &cobra.Command{
			Use:   use,
			Short: short,
			Args:  cobra.ExactArgs(1),
			RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
				w, err := act(cmd, client, args[0])
				if err != nil {
					return err
				}
				return a.print(cmd, workerView(w))
			}),
		}
	}
	cmd.AddCommand(
		action("pause <worker>", "Stop every replica and keep the definition", func(cmd *cobra.Command, client *platform.Client, name string) (*platform.Worker, error) {
			return client.SetWorkerPaused(cmd.Context(), name, true)
		}),
		action("resume <worker>", "Start the replicas of a paused worker again", func(cmd *cobra.Command, client *platform.Client, name string) (*platform.Worker, error) {
			return client.SetWorkerPaused(cmd.Context(), name, false)
		}),
		action("restart <worker>", "Replace the replicas; they read their secrets and pull their image again", func(cmd *cobra.Command, client *platform.Client, name string) (*platform.Worker, error) {
			return client.RestartWorker(cmd.Context(), name)
		}),
	)

	var logs platform.LogOptions
	logsCmd := &cobra.Command{
		Use:   "logs <worker>",
		Short: "Print the recent output of a worker",
		Args:  cobra.ExactArgs(1),
		RunE: a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			result, err := client.WorkerLogs(cmd.Context(), args[0], logs)
			if err != nil {
				return err
			}
			return a.printLogs(cmd, result, result.Lines, result.Truncated, "The worker has no output yet.")
		}),
	}
	logsCmd.Flags().StringVar(&logs.Pod, "pod", "", "only this replica of the worker")
	logsCmd.Flags().IntVar(&logs.TailLines, "tail", 0, "how many lines from the end")
	logsCmd.Flags().IntVar(&logs.SinceSeconds, "since", 0, "only lines of the last N seconds")
	logsCmd.Flags().BoolVar(&logs.Previous, "previous", false, "output of the containers before their last restart")
	cmd.AddCommand(logsCmd)

	cmd.AddCommand(a.deleteCommand("delete <worker>", "Stop a worker and delete it",
		"Delete worker %s? Its replicas stop at once.", "Deleted worker %s.",
		a.sdk(func(cmd *cobra.Command, client *platform.Client, args []string) error {
			return client.DeleteWorker(cmd.Context(), args[0])
		})))
	return cmd
}
