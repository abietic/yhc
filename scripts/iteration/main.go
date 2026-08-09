package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
)

type dependencies struct {
	git          GitSource
	slices       SliceResolver
	openRoot     func(string) (*os.Root, error)
	goos         string
	trackedFiles func(context.Context) ([]string, error)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, defaultDependencies()))
}

func run(args []string, stdout, stderr io.Writer, deps dependencies) int {
	flags := flag.NewFlagSet("iteration", flag.ContinueOnError)
	flags.SetOutput(stderr)
	policyPath := flags.String("policy", "quality/iteration.yaml", "iteration policy path")
	baseRef := flags.String("base", "origin/master", "base Git ref")
	head := flags.String("head", "", "committed head object")
	sliceID := flags.String("slice-id", "", "accepted migration slice identifier")
	format := flags.String("format", "markdown", "output format: json or markdown")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: iteration [flags] plan|evidence|policy-check")
		return 2
	}
	command := flags.Arg(0)
	if !oneOf(command, "plan", "evidence", "policy-check") {
		fmt.Fprintf(stderr, "unknown command %q\n", command)
		return 2
	}
	if !oneOf(*format, "json", "markdown") {
		fmt.Fprintf(stderr, "unknown format %q\n", *format)
		return 2
	}
	if err := validateRepositoryPath(*policyPath); err != nil {
		reportRunError(stderr, err)
		return 1
	}
	if deps.openRoot == nil {
		reportRunError(stderr, errors.New("repository root opener is unavailable"))
		return 1
	}
	repositoryRoot, err := deps.openRoot(".")
	if err != nil {
		reportRunError(stderr, err)
		return 1
	}
	defer repositoryRoot.Close()
	policy, err := loadPolicy(repositoryRoot, *policyPath)
	if err != nil {
		reportRunError(stderr, err)
		return 1
	}

	ctx := context.Background()
	if command == "policy-check" {
		if deps.trackedFiles == nil {
			reportRunError(stderr, errors.New("tracked file source is unavailable"))
			return 1
		}
		tracked, listErr := deps.trackedFiles(ctx)
		if listErr != nil {
			reportRunError(stderr, listErr)
			return 1
		}
		unknown, classifyErr := unclassifiedTrackedPaths(policy, tracked)
		if classifyErr != nil {
			reportRunError(stderr, classifyErr)
			return 1
		}
		if len(unknown) > 0 {
			reportRunError(stderr, fmt.Errorf("unclassified tracked paths: %s", strings.Join(unknown, ", ")))
			return 1
		}
		return 0
	}

	var acceptedSlice *SliceRef
	if *sliceID != "" {
		if deps.slices == nil {
			reportRunError(stderr, errors.New("slice resolver is unavailable"))
			return 1
		}
		acceptedSlice, err = deps.slices.Resolve(ctx, *sliceID)
		if err != nil {
			reportRunError(stderr, err)
			return 1
		}
	}
	if deps.git == nil {
		reportRunError(stderr, errors.New("git source is unavailable"))
		return 1
	}
	snapshot, err := resolveSnapshot(ctx, ".", *baseRef, *head, deps.git)
	if err != nil {
		reportRunError(stderr, err)
		return 1
	}
	plan, err := buildPlan(policy, snapshot, deps.goos, acceptedSlice)
	if err != nil {
		reportRunError(stderr, err)
		return 1
	}

	var output bytes.Buffer
	switch command {
	case "plan":
		if *format == "json" {
			err = renderJSON(plan, &output)
		} else {
			err = renderPlanMarkdown(plan, &output)
		}
	case "evidence":
		evidence := initialEvidence(plan)
		if *format == "json" {
			err = renderJSON(evidence, &output)
		} else {
			err = renderEvidenceMarkdown(evidence, &output)
		}
	}
	if err != nil {
		reportRunError(stderr, err)
		return 1
	}
	if _, err := stdout.Write(output.Bytes()); err != nil {
		reportRunError(stderr, err)
		return 1
	}
	return 0
}

func defaultDependencies() dependencies {
	const root = "."
	return dependencies{
		git:      commandGitSource{root: root},
		slices:   commandSliceResolver{root: root},
		openRoot: os.OpenRoot,
		goos:     runtime.GOOS,
		trackedFiles: func(ctx context.Context) ([]string, error) {
			return commandTrackedFiles(ctx, root)
		},
	}
}

func commandTrackedFiles(ctx context.Context, root string) ([]string, error) {
	output, err := (commandGitSource{root: root}).runUnchecked(ctx, "ls-files", "--full-name", "-z")
	if err != nil {
		return nil, fmt.Errorf("list tracked files: %w", err)
	}
	if len(output) == 0 {
		return nil, nil
	}
	if output[len(output)-1] != 0 {
		return nil, errors.New("list tracked files: truncated NUL-delimited output")
	}
	fields := bytes.Split(output[:len(output)-1], []byte{0})
	paths := make([]string, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		name, normalizeErr := normalizeGitPath(string(field))
		if normalizeErr != nil {
			return nil, normalizeErr
		}
		if _, ok := seen[name]; ok {
			return nil, fmt.Errorf("duplicate tracked path %q", name)
		}
		seen[name] = struct{}{}
		paths = append(paths, name)
	}
	slices.Sort(paths)
	return paths, nil
}

func unclassifiedTrackedPaths(policy Policy, tracked []string) ([]string, error) {
	var unknown []string
	for _, name := range tracked {
		if strings.HasPrefix(name, "build/") {
			continue
		}
		if err := validateRepositoryPath(name); err != nil {
			return nil, err
		}
		covered, err := policyCoversPath(policy, name)
		if err != nil {
			return nil, err
		}
		if !covered {
			unknown = append(unknown, name)
		}
	}
	slices.Sort(unknown)
	return unknown, nil
}

func reportRunError(stderr io.Writer, err error) {
	diagnostic := strings.TrimSpace(err.Error())
	diagnostic = strings.Join(strings.FieldsFunc(diagnostic, func(character rune) bool {
		return character == '\n' || character == '\r'
	}), "; ")
	fmt.Fprintln(stderr, diagnostic)
}
