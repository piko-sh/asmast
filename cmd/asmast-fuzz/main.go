// Copyright 2026 PolitePixels Limited
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// This project stands against fascism, authoritarianism, and all forms of
// oppression. We built this to empower people, not to enable those who would
// strip others of their rights and dignity.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"piko.sh/asmast/architectures"
	"piko.sh/asmast/cmd/asmast-fuzz/internal/fuzz"
	"piko.sh/asmast/internal/corpus"
	"piko.sh/asmast/internal/goasm"
	"piko.sh/safeconv"
	"piko.sh/safedisk"
)

const (
	// filePermissions sets the mode for the temporary go_asm.h.
	filePermissions = 0o600

	// directoryPermissions sets the mode for worker directories.
	directoryPermissions = 0o750

	// defaultDuration is how long a campaign runs by default.
	defaultDuration = 5 * time.Minute

	// maximumWorkers bounds the number of parallel oracle processes.
	maximumWorkers = 256

	// wrapFormat wraps an error with the command prefix.
	wrapFormat = "asmast-fuzz: %w"

	// closeTimeout bounds stopping the oracles once the campaign ends.
	closeTimeout = 30 * time.Second

	// findingsUsage describes the -out flag.
	findingsUsage = "directory for findings; defaults to asmast-fuzz/findings under the user cache directory"
)

var (
	// errFindings reports that disagreements were found.
	errFindings = errors.New("asmast-fuzz: disagreements found")

	// errUsage reports an invalid command line.
	errUsage = errors.New("asmast-fuzz: invalid command line")

	// errFlags marks a flag error already reported by the flag parser.
	errFlags = fmt.Errorf("%w: invalid flags", errUsage)

	// errCloseTimeout is the cause when the oracles take too long to stop.
	errCloseTimeout = errors.New("asmast-fuzz: stopping the oracles timed out")

	// errCampaignOver is the cause when the campaign's duration ends.
	errCampaignOver = errors.New("asmast-fuzz: campaign duration ended")

	// errNoFindingsDirectory reports that -out is needed because the user cache directory is
	// unknown.
	errNoFindingsDirectory = fmt.Errorf("%w: -out is required when the user cache directory is unknown", errUsage)
)

// settings holds the command line.
type settings struct {
	// goarches lists the architectures, or "all".
	goarches string

	// output is the findings directory.
	output string

	// duration is how long to run.
	duration time.Duration

	// seed initialises the shared counter, which increments before each case.
	seed uint64

	// workers is the number of parallel oracle processes.
	workers int
}

// validate checks the command line.
//
// Returns []string which holds the selected architectures.
// Returns error which wraps errUsage for an invalid setting.
func (s settings) validate() ([]string, error) {
	if s.duration <= 0 {
		return nil, fmt.Errorf("%w: -duration must be positive", errUsage)
	}
	if s.workers < 1 || s.workers > maximumWorkers {
		return nil, fmt.Errorf("%w: -workers must be between 1 and %d", errUsage, maximumWorkers)
	}
	selected := architectures.Supported()
	if s.goarches != "all" {
		selected = strings.Split(s.goarches, ",")
	}
	for _, goarch := range selected {
		if !architectures.IsSupported(goarch) {
			return nil, fmt.Errorf("%w: unknown architecture %q", errUsage, goarch)
		}
	}
	if s.output == "" {
		return nil, errNoFindingsDirectory
	}
	return selected, nil
}

// campaign holds what every worker shares.
type campaign struct {
	// counts tracks cases, findings and crashes across workers.
	counts *statistics

	// next hands out seeds.
	next *atomic.Uint64

	// toolchain is the Go toolchain.
	toolchain goasm.Toolchain

	// scratch holds go_asm.h and the workers' directories.
	scratch string

	// output is the findings directory.
	output string

	// selected lists the architectures.
	selected []string
}

// work runs one worker with its own oracle.
//
// Takes worker (int) which numbers the worker.
// Takes oracle (*goasm.Oracle) which is the worker's running oracle.
//
// Returns error which joins setup or runner cleanup failures with any check failure
// observed before cancellation.
func (c *campaign) work(ctx context.Context, worker int, oracle *goasm.Oracle) (err error) {
	directory := filepath.Join(c.scratch, fmt.Sprintf("worker%d", worker))
	if err := os.MkdirAll(directory, directoryPermissions); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	environment := corpus.Environment{Oracle: oracle, IncludeDirectories: []string{c.scratch, filepath.Join(c.toolchain.GOROOT, "pkg", "include")}}
	runners, err := newRunners(c.selected, environment, directory)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeRunners(runners)) }()
	for index := 0; ctx.Err() == nil; index++ {
		if err := c.runOne(ctx, runners[index%len(runners)]); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
	return nil
}

// runOne generates and checks one source, recording and saving any finding.
//
// Takes runner (*fuzz.Runner) which generates and checks the source.
//
// Returns error when the check or saving fails.
func (c *campaign) runOne(ctx context.Context, runner *fuzz.Runner) error {
	seed := c.next.Add(1)
	finding, crashed, err := runner.Run(ctx, seed)
	if err != nil {
		return err
	}
	c.counts.cases.Add(1)
	if crashed {
		c.counts.crashes.Add(1)
	}
	if finding == nil {
		return nil
	}
	c.counts.findings.Add(1)
	path, err := fuzz.Save(c.output, finding)
	if err != nil {
		return err
	}
	detail := "no mismatch details"
	if len(finding.Mismatches) > 0 {
		detail = finding.Mismatches[0].String()
	}
	_, _ = fmt.Printf("finding (%s, seed %d): %s\n  %s\n", finding.GOARCH, seed, path, detail)
	return nil
}

// summary records the totals for a completed campaign.
type summary struct {
	// cases counts generated sources.
	cases int64

	// findings counts disagreements.
	findings int64

	// crashes counts Go assembler panics.
	crashes int64
}

// statistics tracks campaign totals with atomic counters.
type statistics struct {
	// cases counts generated sources.
	cases atomic.Int64

	// findings counts disagreements.
	findings atomic.Int64

	// crashes counts Go assembler panics.
	crashes atomic.Int64
}

// main runs the requested command and cancels it on interrupt.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := exitCode(parseAndRun(ctx, os.Args[1:]))
	stop()
	os.Exit(code)
}

// parseAndRun parses the arguments and runs the campaign or subcommand they describe.
//
// Takes arguments ([]string) which are the command-line arguments.
//
// Returns error when the arguments are invalid, the campaign fails, or it has findings.
func parseAndRun(ctx context.Context, arguments []string) error {
	err := dispatch(ctx, arguments)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

// dispatch runs the subcommand the arguments name, or a campaign.
//
// Takes arguments ([]string) which are the command-line arguments.
//
// Returns error when the arguments are invalid, the work fails, or there are findings.
func dispatch(ctx context.Context, arguments []string) error {
	if len(arguments) > 0 {
		switch arguments[0] {
		case "triage":
			return runTriage(arguments[1:], os.Stdout, os.Stderr)
		case "promote":
			return runPromote(ctx, arguments[1:], os.Stdout, os.Stderr)
		}
	}
	current, err := parseSettings(arguments)
	if err != nil {
		return err
	}
	_, err = run(ctx, current)
	return err
}

// parseFlags parses arguments with a flag set, which reports its own errors.
//
// Takes flags (*flag.FlagSet) which declares the flags.
// Takes arguments ([]string) which are the arguments to parse.
//
// Returns error which wraps errFlags and the flag package's error when parsing fails.
func parseFlags(flags *flag.FlagSet, arguments []string) error {
	if err := flags.Parse(arguments); err != nil {
		return fmt.Errorf("%w: %w", errFlags, err)
	}
	return nil
}

// parseSettings reads the campaign settings from command-line arguments.
//
// Takes arguments ([]string) which are the arguments, without the program name.
//
// Returns settings which holds the parsed values.
// Returns error which wraps errFlags when the arguments cannot be parsed.
func parseSettings(arguments []string) (settings, error) {
	flags := flag.NewFlagSet("asmast-fuzz", flag.ContinueOnError)
	goarches := flags.String("arch", "all", "comma-separated GOARCH list, or all")
	duration := flags.Duration("duration", defaultDuration, "how long to run")
	seed := flags.Uint64("seed", safeconv.Int64ToUint64(time.Now().UnixNano()), "first tape seed")
	workers := flags.Int("workers", min(runtime.NumCPU(), maximumWorkers), "parallel oracle processes")
	output := flags.String("out", defaultFindingsDirectory(), findingsUsage)
	if err := parseFlags(flags, arguments); err != nil {
		return settings{}, err
	}
	return settings{goarches: *goarches, duration: *duration, seed: *seed, workers: *workers, output: *output}, nil
}

// exitCode prints errors that the flag parser has not already reported.
//
// Takes err (error) which is the campaign's result.
//
// Returns int which is 0 on success, 1 for findings and 2 for other failures.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if !errors.Is(err, errFlags) {
		_, _ = fmt.Fprintln(os.Stderr, err)
	}
	if errors.Is(err, errFindings) {
		return 1
	}
	return 2
}

// run starts the campaign timer after all oracles are ready. The first worker failure
// cancels the others.
//
// Takes options (settings) which is the command line.
//
// Returns summary which holds the totals or zero counts if setup or a worker failed.
// Returns error which combines setup or worker failures or errFindings with any cleanup
// errors.
func run(ctx context.Context, options settings) (result summary, err error) {
	selected, err := options.validate()
	if err != nil {
		return result, err
	}
	toolchain, err := goasm.Detect(ctx)
	if err != nil {
		return result, err
	}
	scratch, err := os.MkdirTemp("", "asmast-fuzz")
	if err != nil {
		return result, fmt.Errorf(wrapFormat, err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(scratch)) }()
	if err := writeEmptyHeader(scratch); err != nil {
		return result, err
	}
	oracles, err := startOracles(ctx, options.workers)
	if err != nil {
		if ctx.Err() != nil {
			return result, nil
		}
		return result, err
	}
	defer func() { err = errors.Join(err, closeOracles(ctx, oracles)) }()
	ctx, cancelCause := context.WithCancelCause(ctx)
	defer cancelCause(nil)
	ctx, cancel := context.WithTimeoutCause(ctx, options.duration, errCampaignOver)
	defer cancel()
	var counts statistics
	var next atomic.Uint64
	next.Store(options.seed)
	shared := &campaign{counts: &counts, next: &next, toolchain: toolchain, selected: selected, scratch: scratch, output: options.output}
	var group sync.WaitGroup
	failures := make([]error, options.workers)
	for worker, oracle := range oracles {
		group.Go(func() {
			if workError := shared.work(ctx, worker, oracle); workError != nil {
				failures[worker] = workError
				cancelCause(workError)
			}
		})
	}
	group.Wait()
	if err := errors.Join(failures...); err != nil {
		return result, err
	}
	result = summary{cases: counts.cases.Load(), findings: counts.findings.Load(), crashes: counts.crashes.Load()}
	_, _ = fmt.Printf("%d cases, %d findings, %d Go assembler crashes, seeds from %d\n", result.cases, result.findings, result.crashes, options.seed)
	if result.findings > 0 {
		return result, errFindings
	}
	return result, nil
}

// startOracles starts one oracle per worker, stopping those already started when one
// fails.
//
// Takes count (int) which is the number of oracles.
//
// Returns []*goasm.Oracle which holds the running oracles.
// Returns error when an oracle cannot start.
func startOracles(ctx context.Context, count int) ([]*goasm.Oracle, error) {
	oracles := make([]*goasm.Oracle, 0, count)
	for range count {
		oracle, err := goasm.StartOracle(ctx)
		if err != nil {
			return nil, errors.Join(err, closeOracles(ctx, oracles))
		}
		oracles = append(oracles, oracle)
	}
	return oracles, nil
}

// closeOracles gives all oracles a shared shutdown deadline independent of cancellation.
//
// Takes oracles ([]*goasm.Oracle) which holds the oracles.
//
// Returns error which joins every failure to stop.
func closeOracles(ctx context.Context, oracles []*goasm.Oracle) error {
	ctx, cancel := context.WithTimeoutCause(context.WithoutCancel(ctx), closeTimeout, errCloseTimeout)
	defer cancel()
	failures := make([]error, 0, len(oracles))
	for _, oracle := range oracles {
		failures = append(failures, oracle.Close(ctx))
	}
	return errors.Join(failures...)
}

// defaultFindingsDirectory locates asmast-fuzz/findings under the user cache directory.
//
// Returns string which holds the path or is empty when -out is required.
func defaultFindingsDirectory() string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cache, "asmast-fuzz", "findings")
}

// writeEmptyHeader writes the empty go_asm.h the oracle reads.
//
// Takes directory (string) which is the scratch directory.
//
// Returns error when the header cannot be written.
func writeEmptyHeader(directory string) error {
	sandbox, err := safedisk.NewSandbox(directory, safedisk.ModeReadWrite)
	if err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	writeError := sandbox.WriteFile("go_asm.h", nil, filePermissions)
	if err := errors.Join(writeError, sandbox.Close()); err != nil {
		return fmt.Errorf(wrapFormat, err)
	}
	return nil
}

// newRunners creates a runner per architecture, closing those already created when one
// fails.
//
// Takes selected ([]string) which lists the architectures.
// Takes environment (corpus.Environment) which holds the oracle.
// Takes directory (string) which is the worker's scratch directory.
//
// Returns []*fuzz.Runner which holds the runners.
// Returns error when a runner cannot be created.
func newRunners(selected []string, environment corpus.Environment, directory string) ([]*fuzz.Runner, error) {
	runners := make([]*fuzz.Runner, 0, len(selected))
	for _, goarch := range selected {
		runner, err := fuzz.NewRunner(goarch, environment, directory)
		if err != nil {
			return nil, errors.Join(err, closeRunners(runners))
		}
		runners = append(runners, runner)
	}
	return runners, nil
}

// closeRunners closes all runners.
//
// Takes runners ([]*fuzz.Runner) which holds the runners.
//
// Returns error which joins every close failure.
func closeRunners(runners []*fuzz.Runner) error {
	failures := make([]error, 0, len(runners))
	for _, runner := range runners {
		failures = append(failures, runner.Close())
	}
	return errors.Join(failures...)
}
