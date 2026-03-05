package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"apictl/internal/config"
	"apictl/internal/httpclient"
	"apictl/internal/openapi"
	"apictl/internal/scenario"
)

var errUsage = errors.New("usage")

const defaultTimeout = 30 * time.Second

// Run executes the CLI with process args.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	var err error
	switch args[0] {
	case "request":
		err = runRequest(args[1:], stdout, stderr)
	case "profile":
		err = runProfile(args[1:], stdout, stderr)
	case "scenario":
		err = runScenario(args[1:], stdout, stderr)
	case "openapi":
		err = runOpenAPI(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		err = usagef("unknown command %q", args[0])
	}

	if err == nil {
		return 0
	}

	fmt.Fprintf(stderr, "error: %v\n", err)
	if errors.Is(err, errUsage) {
		return 2
	}
	return 1
}

func runRequest(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("request", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var profileName string
	var baseURL string
	var body string
	var bodyFile string
	var timeoutValue string
	var configPathFlag string
	var expectStatus int
	var noPretty bool
	var showHeaders bool
	var headerFlags stringSliceFlag
	var queryFlags stringSliceFlag

	fs.StringVar(&profileName, "profile", "", "Profile name for defaults (base URL, headers, timeout)")
	fs.StringVar(&baseURL, "base-url", "", "Override base URL")
	fs.Var(&headerFlags, "header", "Header as key=value. Repeatable")
	fs.Var(&queryFlags, "query", "Query param as key=value. Repeatable")
	fs.StringVar(&body, "body", "", "Raw request body")
	fs.StringVar(&bodyFile, "body-file", "", "Path to request body file")
	fs.StringVar(&timeoutValue, "timeout", "", "Request timeout (e.g. 30s)")
	fs.IntVar(&expectStatus, "expect-status", 0, "Expected status code. Non-zero enables assertion")
	fs.BoolVar(&noPretty, "no-pretty", false, "Disable JSON pretty-printing")
	fs.BoolVar(&showHeaders, "show-headers", false, "Print response headers")
	fs.StringVar(&configPathFlag, "config", "", "Path to config file")

	if err := fs.Parse(normalizeArgsForFlagSet(args, 2)); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}

	positionals := fs.Args()
	if len(positionals) != 2 {
		return usagef("request expects METHOD and PATH. Example: apictl request --profile local GET /health")
	}

	if body != "" && bodyFile != "" {
		return usagef("provide only one of --body or --body-file")
	}

	method := strings.ToUpper(strings.TrimSpace(positionals[0]))
	reqPath := strings.TrimSpace(positionals[1])
	if method == "" || reqPath == "" {
		return usagef("method and path are required")
	}

	cfgPath, err := resolveConfigPath(configPathFlag)
	if err != nil {
		return fmt.Errorf("resolve config path: %w", err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	mergedHeaders := map[string]string{}
	requestTimeout := defaultTimeout

	if profileName == "" {
		profileName = cfg.ActiveProfile
	}

	if profileName != "" {
		profile, ok := cfg.Profiles[profileName]
		if !ok {
			return usagef("profile %q not found", profileName)
		}
		for k, v := range profile.Headers {
			mergedHeaders[k] = v
		}
		if baseURL == "" {
			baseURL = profile.BaseURL
		}
		if profile.Timeout != "" {
			parsed, err := time.ParseDuration(profile.Timeout)
			if err != nil {
				return fmt.Errorf("parse profile timeout %q: %w", profile.Timeout, err)
			}
			requestTimeout = parsed
		}
	}

	if timeoutValue != "" {
		parsed, err := time.ParseDuration(timeoutValue)
		if err != nil {
			return usagef("invalid --timeout value %q", timeoutValue)
		}
		requestTimeout = parsed
	}

	cmdHeaders, err := parseKeyValueSlice(headerFlags)
	if err != nil {
		return usagef("invalid --header: %v", err)
	}
	for k, v := range cmdHeaders {
		mergedHeaders[k] = v
	}

	queries, err := parseKeyValueSlice(queryFlags)
	if err != nil {
		return usagef("invalid --query: %v", err)
	}

	bodyBytes := []byte(body)
	if bodyFile != "" {
		data, err := os.ReadFile(bodyFile)
		if err != nil {
			return fmt.Errorf("read body file %q: %w", bodyFile, err)
		}
		bodyBytes = data
	}

	_, err = executeRequestAndPrint(stdout, requestExecution{
		Method:       method,
		Path:         reqPath,
		BaseURL:      baseURL,
		Headers:      mergedHeaders,
		Query:        queries,
		Body:         bodyBytes,
		Timeout:      requestTimeout,
		ExpectStatus: expectStatus,
		NoPretty:     noPretty,
		ShowHeaders:  showHeaders,
	})
	return err
}

func runProfile(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usagef("profile requires a subcommand: set, use, list, show, delete")
	}

	switch args[0] {
	case "set":
		return runProfileSet(args[1:], stdout, stderr)
	case "use":
		return runProfileUse(args[1:], stdout, stderr)
	case "list":
		return runProfileList(args[1:], stdout, stderr)
	case "show":
		return runProfileShow(args[1:], stdout, stderr)
	case "delete":
		return runProfileDelete(args[1:], stdout, stderr)
	default:
		return usagef("unknown profile subcommand %q", args[0])
	}
}

func runProfileSet(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("profile set", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var baseURL string
	var timeoutValue string
	var configPathFlag string
	var activate bool
	var headerFlags stringSliceFlag

	fs.StringVar(&baseURL, "base-url", "", "Base URL for the profile")
	fs.Var(&headerFlags, "header", "Default header as key=value. Repeatable")
	fs.StringVar(&timeoutValue, "timeout", "", "Default timeout (e.g. 30s)")
	fs.BoolVar(&activate, "activate", true, "Set as active profile")
	fs.StringVar(&configPathFlag, "config", "", "Path to config file")

	if err := fs.Parse(normalizeArgsForFlagSet(args, 1)); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}

	positionals := fs.Args()
	if len(positionals) != 1 {
		return usagef("profile set expects NAME")
	}

	name := strings.TrimSpace(positionals[0])
	if name == "" {
		return usagef("profile name is required")
	}
	if baseURL == "" {
		return usagef("--base-url is required")
	}

	if _, err := url.ParseRequestURI(baseURL); err != nil {
		return usagef("invalid --base-url %q", baseURL)
	}

	if timeoutValue != "" {
		if _, err := time.ParseDuration(timeoutValue); err != nil {
			return usagef("invalid --timeout value %q", timeoutValue)
		}
	}

	headers, err := parseKeyValueSlice(headerFlags)
	if err != nil {
		return usagef("invalid --header: %v", err)
	}

	cfgPath, err := resolveConfigPath(configPathFlag)
	if err != nil {
		return fmt.Errorf("resolve config path: %w", err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	cfg.Profiles[name] = config.Profile{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Headers: headers,
		Timeout: timeoutValue,
	}
	if activate {
		cfg.ActiveProfile = name
	}

	if err := config.Save(cfgPath, cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}

	fmt.Fprintf(stdout, "saved profile %q\n", name)
	if activate {
		fmt.Fprintf(stdout, "active profile set to %q\n", name)
	}
	fmt.Fprintf(stdout, "config: %s\n", cfgPath)
	return nil
}

func runProfileUse(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("profile use", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var configPathFlag string
	fs.StringVar(&configPathFlag, "config", "", "Path to config file")

	if err := fs.Parse(normalizeArgsForFlagSet(args, 1)); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}

	positionals := fs.Args()
	if len(positionals) != 1 {
		return usagef("profile use expects NAME")
	}

	name := strings.TrimSpace(positionals[0])
	if name == "" {
		return usagef("profile name is required")
	}

	cfgPath, err := resolveConfigPath(configPathFlag)
	if err != nil {
		return fmt.Errorf("resolve config path: %w", err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if _, ok := cfg.Profiles[name]; !ok {
		return usagef("profile %q not found", name)
	}

	cfg.ActiveProfile = name
	if err := config.Save(cfgPath, cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}

	fmt.Fprintf(stdout, "active profile set to %q\n", name)
	return nil
}

func runProfileList(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("profile list", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var configPathFlag string
	fs.StringVar(&configPathFlag, "config", "", "Path to config file")

	if err := fs.Parse(normalizeArgsForFlagSet(args, 1)); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	if len(fs.Args()) != 0 {
		return usagef("profile list does not take positional arguments")
	}

	cfgPath, err := resolveConfigPath(configPathFlag)
	if err != nil {
		return fmt.Errorf("resolve config path: %w", err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if len(cfg.Profiles) == 0 {
		fmt.Fprintln(stdout, "no profiles configured")
		return nil
	}

	names := make([]string, 0, len(cfg.Profiles))
	for name := range cfg.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		profile := cfg.Profiles[name]
		marker := " "
		if cfg.ActiveProfile == name {
			marker = "*"
		}
		fmt.Fprintf(stdout, "%s %s -> %s\n", marker, name, profile.BaseURL)
	}
	return nil
}

func runProfileShow(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("profile show", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var configPathFlag string
	fs.StringVar(&configPathFlag, "config", "", "Path to config file")

	if err := fs.Parse(normalizeArgsForFlagSet(args, 1)); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}

	cfgPath, err := resolveConfigPath(configPathFlag)
	if err != nil {
		return fmt.Errorf("resolve config path: %w", err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	name := cfg.ActiveProfile
	if len(fs.Args()) > 1 {
		return usagef("profile show takes zero or one positional argument")
	}
	if len(fs.Args()) == 1 {
		name = strings.TrimSpace(fs.Args()[0])
	}

	if name == "" {
		return usagef("no active profile is set; provide a profile name")
	}

	profile, ok := cfg.Profiles[name]
	if !ok {
		return usagef("profile %q not found", name)
	}

	payload := struct {
		Name      string         `json:"name"`
		IsActive  bool           `json:"is_active"`
		Profile   config.Profile `json:"profile"`
		ConfigRef string         `json:"config_path"`
	}{
		Name:      name,
		IsActive:  cfg.ActiveProfile == name,
		Profile:   profile,
		ConfigRef: cfgPath,
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal profile output: %w", err)
	}
	fmt.Fprintf(stdout, "%s\n", data)
	return nil
}

func runProfileDelete(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("profile delete", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var configPathFlag string
	fs.StringVar(&configPathFlag, "config", "", "Path to config file")

	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}

	positionals := fs.Args()
	if len(positionals) != 1 {
		return usagef("profile delete expects NAME")
	}

	name := strings.TrimSpace(positionals[0])
	if name == "" {
		return usagef("profile name is required")
	}

	cfgPath, err := resolveConfigPath(configPathFlag)
	if err != nil {
		return fmt.Errorf("resolve config path: %w", err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	if _, ok := cfg.Profiles[name]; !ok {
		return usagef("profile %q not found", name)
	}

	delete(cfg.Profiles, name)
	if cfg.ActiveProfile == name {
		cfg.ActiveProfile = ""
	}

	if err := config.Save(cfgPath, cfg); err != nil {
		return fmt.Errorf("save config: %w", err)
	}

	fmt.Fprintf(stdout, "deleted profile %q\n", name)
	return nil
}

func runScenario(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usagef("scenario requires a subcommand: run")
	}

	switch args[0] {
	case "run":
		return runScenarioRun(args[1:], stdout, stderr)
	default:
		return usagef("unknown scenario subcommand %q", args[0])
	}
}

func runScenarioRun(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("scenario run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var profileNameFlag string
	var baseURLFlag string
	var configPathFlag string
	var continueOnErrorFlag bool
	var noPretty bool
	var showHeaders bool

	fs.StringVar(&profileNameFlag, "profile", "", "Profile name override")
	fs.StringVar(&baseURLFlag, "base-url", "", "Base URL override")
	fs.StringVar(&configPathFlag, "config", "", "Path to config file")
	fs.BoolVar(&continueOnErrorFlag, "continue-on-error", false, "Continue executing subsequent steps after failure")
	fs.BoolVar(&noPretty, "no-pretty", false, "Disable JSON pretty-printing")
	fs.BoolVar(&showHeaders, "show-headers", false, "Print response headers")

	if err := fs.Parse(normalizeArgsForFlagSet(args, 1)); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}

	positionals := fs.Args()
	if len(positionals) != 1 {
		return usagef("scenario run expects FILE")
	}

	filePath := strings.TrimSpace(positionals[0])
	if filePath == "" {
		return usagef("scenario file path is required")
	}

	def, err := scenario.Load(filePath)
	if err != nil {
		return err
	}

	cfgPath, err := resolveConfigPath(configPathFlag)
	if err != nil {
		return fmt.Errorf("resolve config path: %w", err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	defaultHeaders := map[string]string{}
	defaultQuery := map[string]string{}
	requestTimeout := defaultTimeout
	baseURL := ""

	profileName := strings.TrimSpace(profileNameFlag)
	if profileName == "" {
		profileName = def.Profile
	}
	if profileName == "" {
		profileName = cfg.ActiveProfile
	}

	if profileName != "" {
		profile, ok := cfg.Profiles[profileName]
		if !ok {
			return usagef("profile %q not found", profileName)
		}
		mergeStringMap(defaultHeaders, profile.Headers)
		baseURL = profile.BaseURL

		if profile.Timeout != "" {
			parsed, err := time.ParseDuration(profile.Timeout)
			if err != nil {
				return fmt.Errorf("parse profile timeout %q: %w", profile.Timeout, err)
			}
			requestTimeout = parsed
		}
	}

	if def.Timeout != "" {
		parsed, err := time.ParseDuration(def.Timeout)
		if err != nil {
			return fmt.Errorf("parse scenario timeout %q: %w", def.Timeout, err)
		}
		requestTimeout = parsed
	}

	if def.BaseURL != "" {
		baseURL = def.BaseURL
	}
	if strings.TrimSpace(baseURLFlag) != "" {
		baseURL = strings.TrimRight(strings.TrimSpace(baseURLFlag), "/")
	}

	mergeStringMap(defaultHeaders, def.Headers)
	mergeStringMap(defaultQuery, def.Query)

	continueOnError := def.ContinueOnError || continueOnErrorFlag
	scenarioName := def.Name
	if scenarioName == "" {
		scenarioName = filepath.Base(filePath)
	}

	fmt.Fprintf(stdout, "SCENARIO %s\n", scenarioName)
	fmt.Fprintf(stdout, "STEPS    %d\n", len(def.Steps))

	failures := 0
	scenarioDir := filepath.Dir(filePath)

	for i, step := range def.Steps {
		stepName := step.Name
		if stepName == "" {
			stepName = fmt.Sprintf("%s %s", step.Method, step.Path)
		}
		fmt.Fprintf(stdout, "\nSTEP %d/%d %s\n", i+1, len(def.Steps), stepName)

		stepHeaders := cloneStringMap(defaultHeaders)
		mergeStringMap(stepHeaders, step.Headers)

		stepQuery := cloneStringMap(defaultQuery)
		mergeStringMap(stepQuery, step.Query)

		stepTimeout := requestTimeout
		if step.Timeout != "" {
			parsed, err := time.ParseDuration(step.Timeout)
			if err != nil {
				failures++
				fmt.Fprintf(stdout, "RESULT   FAIL (%v)\n", err)
				if !continueOnError {
					return fmt.Errorf("step %d: %w", i+1, err)
				}
				continue
			}
			stepTimeout = parsed
		}

		bodyBytes, err := resolveScenarioStepBody(step, scenarioDir)
		if err != nil {
			failures++
			fmt.Fprintf(stdout, "RESULT   FAIL (%v)\n", err)
			if !continueOnError {
				return fmt.Errorf("step %d: %w", i+1, err)
			}
			continue
		}

		_, err = executeRequestAndPrint(stdout, requestExecution{
			Method:       step.Method,
			Path:         step.Path,
			BaseURL:      baseURL,
			Headers:      stepHeaders,
			Query:        stepQuery,
			Body:         bodyBytes,
			Timeout:      stepTimeout,
			ExpectStatus: step.ExpectStatus,
			NoPretty:     noPretty,
			ShowHeaders:  showHeaders,
		})
		if err != nil {
			failures++
			fmt.Fprintf(stdout, "RESULT   FAIL (%v)\n", err)
			if !continueOnError {
				return fmt.Errorf("step %d (%s): %w", i+1, stepName, err)
			}
			continue
		}

		fmt.Fprintln(stdout, "RESULT   PASS")
	}

	if failures > 0 {
		return fmt.Errorf("scenario %q completed with %d failed step(s)", scenarioName, failures)
	}

	fmt.Fprintln(stdout, "\nSCENARIO RESULT PASS")
	return nil
}

func runOpenAPI(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usagef("openapi requires a subcommand: run")
	}

	switch args[0] {
	case "run":
		return runOpenAPIRun(args[1:], stdout, stderr)
	default:
		return usagef("unknown openapi subcommand %q", args[0])
	}
}

func runOpenAPIRun(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("openapi run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var profileName string
	var baseURL string
	var configPathFlag string
	var continueOnError bool
	var failFast bool
	var verbose bool
	var noPretty bool
	var showHeaders bool
	var reportFilePath string
	var headerFlags stringSliceFlag

	fs.StringVar(&profileName, "profile", "", "Profile name for default headers/base URL")
	fs.StringVar(&baseURL, "base-url", "", "Base URL override (required if profile has no base URL)")
	fs.StringVar(&configPathFlag, "config", "", "Path to config file")
	fs.BoolVar(&continueOnError, "continue-on-error", true, "Continue executing subsequent operations after failure")
	fs.BoolVar(&failFast, "fail-fast", false, "Stop at first failed operation")
	fs.BoolVar(&verbose, "verbose", false, "Print full request/response details for each operation")
	fs.BoolVar(&noPretty, "no-pretty", false, "Disable JSON pretty-printing")
	fs.BoolVar(&showHeaders, "show-headers", false, "Print response headers")
	fs.StringVar(&reportFilePath, "report-file", "", "Path to write JSON report")
	fs.Var(&headerFlags, "header", "Header override as key=value. Repeatable")

	normalizedArgs := normalizeArgsForFlagSet(args, 1)
	if len(args) >= 2 && !strings.HasPrefix(args[0], "-") && !strings.HasPrefix(args[1], "-") {
		normalizedArgs = normalizeArgsForFlagSet(args, 2)
	}
	if err := fs.Parse(normalizedArgs); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}

	positionals := fs.Args()
	var specPath string
	switch len(positionals) {
	case 1:
		specPath = strings.TrimSpace(positionals[0])
	case 2:
		if strings.TrimSpace(baseURL) != "" {
			return usagef("provide base URL either via --base-url or as positional argument, not both")
		}
		baseURL = strings.TrimSpace(positionals[0])
		specPath = strings.TrimSpace(positionals[1])
	default:
		return usagef("openapi run expects SPEC_FILE or BASE_URL SPEC_FILE")
	}
	if specPath == "" {
		return usagef("OpenAPI spec path is required")
	}
	if failFast {
		continueOnError = false
	}
	if strings.TrimSpace(reportFilePath) == "" {
		reportFilePath = defaultOpenAPIReportPath()
	}
	if absPath, err := filepath.Abs(reportFilePath); err == nil {
		reportFilePath = absPath
	}

	cfgPath, err := resolveConfigPath(configPathFlag)
	if err != nil {
		return fmt.Errorf("resolve config path: %w", err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	defaultHeaders := map[string]string{}
	if profileName == "" {
		profileName = cfg.ActiveProfile
	}
	if profileName != "" {
		profile, ok := cfg.Profiles[profileName]
		if !ok {
			return usagef("profile %q not found", profileName)
		}
		mergeStringMap(defaultHeaders, profile.Headers)
		if strings.TrimSpace(baseURL) == "" {
			baseURL = profile.BaseURL
		}
	}

	overrides, err := parseKeyValueSlice(headerFlags)
	if err != nil {
		return usagef("invalid --header: %v", err)
	}
	mergeStringMap(defaultHeaders, overrides)

	plan, err := openapi.LoadPlan(specPath, baseURL)
	if err != nil {
		return err
	}

	fmt.Fprintf(stdout, "OPENAPI SPEC %s\n", specPath)
	fmt.Fprintf(stdout, "BASE URL    %s\n", plan.BaseURL)
	fmt.Fprintf(stdout, "OPERATIONS  %d\n", len(plan.Steps))
	fmt.Fprintf(stdout, "REPORT FILE %s\n", reportFilePath)

	if len(plan.Warnings) > 0 {
		fmt.Fprintln(stdout, "WARNINGS")
		for _, warning := range plan.Warnings {
			fmt.Fprintf(stdout, "- %s\n", warning)
		}
	}

	failures := 0
	passes := 0
	results := make([]openAPIOperationReportEntry, 0, len(plan.Steps))
	for i, step := range plan.Steps {
		headers := cloneStringMap(defaultHeaders)
		mergeStringMap(headers, step.Headers)

		execution := requestExecution{
			Method:      step.Method,
			Path:        step.Path,
			BaseURL:     plan.BaseURL,
			Headers:     headers,
			Query:       step.Query,
			Body:        step.Body,
			Timeout:     defaultTimeout,
			NoPretty:    noPretty,
			ShowHeaders: showHeaders,
		}

		response, requestErr := executeRequest(execution)
		entry := openAPIOperationReportEntry{
			Index:    i + 1,
			Name:     step.Name,
			Method:   step.Method,
			Path:     step.Path,
			Expected: step.Expected.String(),
		}

		if response != nil {
			entry.RequestURL = response.RequestURL
			entry.StatusCode = response.Response.StatusCode
			entry.DurationMS = response.Duration.Milliseconds()
			entry.ResponsePreview = compactMessage(string(response.Response.Body), 500)
		}

		if requestErr != nil {
			failures++
			entry.Passed = false
			entry.Error = requestErr.Error()
			fmt.Fprintf(
				stdout,
				"[%d/%d] FAIL %s :: %s %s expected=%s reason=%s\n",
				i+1,
				len(plan.Steps),
				step.Name,
				step.Method,
				step.Path,
				step.Expected.String(),
				compactMessage(entry.Error, 200),
			)
			results = append(results, entry)
			if !continueOnError {
				break
			}
			continue
		}

		if verbose && response != nil {
			printExecutionResponse(stdout, step.Method, response, noPretty, showHeaders)
		}

		if !step.Expected.Match(response.Response.StatusCode) {
			failures++
			entry.Passed = false
			reason := fmt.Sprintf("expected %s, got %d", step.Expected.String(), response.Response.StatusCode)
			if extracted := extractAPIErrorMessage(response.Response.Body); extracted != "" {
				reason = fmt.Sprintf("%s (%s)", reason, extracted)
			}
			entry.Error = reason
			fmt.Fprintf(
				stdout,
				"[%d/%d] FAIL %s :: %s %s status=%d expected=%s reason=%s\n",
				i+1,
				len(plan.Steps),
				step.Name,
				step.Method,
				step.Path,
				response.Response.StatusCode,
				step.Expected.String(),
				compactMessage(reason, 200),
			)
			results = append(results, entry)
			if !continueOnError {
				break
			}
			continue
		}

		passes++
		entry.Passed = true
		fmt.Fprintf(
			stdout,
			"[%d/%d] PASS %s :: %s %s status=%d duration=%s\n",
			i+1,
			len(plan.Steps),
			step.Name,
			step.Method,
			step.Path,
			response.Response.StatusCode,
			response.Duration.Round(time.Millisecond),
		)
		results = append(results, entry)
	}

	report := openAPIExecutionReport{
		GeneratedAt:      time.Now().UTC().Format(time.RFC3339),
		SpecPath:         specPath,
		BaseURL:          plan.BaseURL,
		TotalOperations:  len(plan.Steps),
		Executed:         len(results),
		PassedOperations: passes,
		FailedOperations: failures,
		Warnings:         plan.Warnings,
		Results:          results,
	}
	if err := writeOpenAPIExecutionReport(reportFilePath, report); err != nil {
		return fmt.Errorf("write OpenAPI report file: %w", err)
	}

	fmt.Fprintf(stdout, "\nSUMMARY PASS=%d FAIL=%d EXECUTED=%d TOTAL=%d\n", passes, failures, len(results), len(plan.Steps))

	if failures > 0 {
		return fmt.Errorf("OpenAPI run completed with %d failed operation(s). Report: %s", failures, reportFilePath)
	}

	fmt.Fprintf(stdout, "\nOPENAPI RESULT PASS. Report: %s\n", reportFilePath)
	return nil
}

type requestExecution struct {
	Method       string
	Path         string
	BaseURL      string
	Headers      map[string]string
	Query        map[string]string
	Body         []byte
	Timeout      time.Duration
	ExpectStatus int
	NoPretty     bool
	ShowHeaders  bool
}

type executedRequestResponse struct {
	Method     string
	RequestURL string
	Response   *httpclient.Response
	Duration   time.Duration
}

type openAPIExecutionReport struct {
	GeneratedAt      string                        `json:"generated_at"`
	SpecPath         string                        `json:"spec_path"`
	BaseURL          string                        `json:"base_url"`
	TotalOperations  int                           `json:"total_operations"`
	Executed         int                           `json:"executed"`
	PassedOperations int                           `json:"passed_operations"`
	FailedOperations int                           `json:"failed_operations"`
	Warnings         []string                      `json:"warnings,omitempty"`
	Results          []openAPIOperationReportEntry `json:"results"`
}

type openAPIOperationReportEntry struct {
	Index           int    `json:"index"`
	Name            string `json:"name"`
	Method          string `json:"method"`
	Path            string `json:"path"`
	RequestURL      string `json:"request_url,omitempty"`
	Expected        string `json:"expected"`
	StatusCode      int    `json:"status_code,omitempty"`
	DurationMS      int64  `json:"duration_ms,omitempty"`
	Passed          bool   `json:"passed"`
	Error           string `json:"error,omitempty"`
	ResponsePreview string `json:"response_preview,omitempty"`
}

func executeRequestAndPrint(stdout io.Writer, execution requestExecution) (int, error) {
	response, err := executeRequest(execution)
	if err != nil {
		return 0, err
	}

	printExecutionResponse(stdout, execution.Method, response, execution.NoPretty, execution.ShowHeaders)

	if execution.ExpectStatus > 0 && response.Response.StatusCode != execution.ExpectStatus {
		return response.Response.StatusCode, fmt.Errorf("expected status %d, got %d", execution.ExpectStatus, response.Response.StatusCode)
	}

	return response.Response.StatusCode, nil
}

func executeRequest(execution requestExecution) (*executedRequestResponse, error) {
	headers := cloneStringMap(execution.Headers)
	if len(execution.Body) > 0 {
		if _, ok := findHeaderInsensitive(headers, "Content-Type"); !ok {
			headers["Content-Type"] = "application/json"
		}
	}

	timeout := execution.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}

	requestURL, err := httpclient.BuildURL(execution.BaseURL, execution.Path, execution.Query)
	if err != nil {
		return nil, fmt.Errorf("build request URL: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	resp, elapsed, err := httpclient.Do(ctx, httpclient.Request{
		Method:  execution.Method,
		URL:     requestURL,
		Headers: headers,
		Body:    execution.Body,
	})
	if err != nil {
		return nil, err
	}

	return &executedRequestResponse{
		Method:     execution.Method,
		RequestURL: requestURL,
		Response:   resp,
		Duration:   elapsed,
	}, nil
}

func printExecutionResponse(stdout io.Writer, method string, response *executedRequestResponse, noPretty, showHeaders bool) {
	fmt.Fprintf(stdout, "REQUEST  %s %s\n", method, response.RequestURL)
	fmt.Fprintf(stdout, "STATUS   %s\n", response.Response.Status)
	fmt.Fprintf(stdout, "DURATION %s\n", response.Duration.Round(time.Millisecond))

	if showHeaders {
		fmt.Fprintln(stdout, "HEADERS")
		for _, line := range sortedHeaderLines(response.Response.Headers) {
			fmt.Fprintf(stdout, "%s\n", line)
		}
	}

	if len(response.Response.Body) > 0 {
		fmt.Fprintln(stdout, "BODY")
		formatted := string(response.Response.Body)
		if !noPretty {
			if prettyBody, ok := prettyJSON(response.Response.Body); ok {
				formatted = prettyBody
			}
		}
		fmt.Fprintln(stdout, formatted)
	}
}

func extractAPIErrorMessage(body []byte) string {
	if len(body) == 0 {
		return ""
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err == nil {
		for _, key := range []string{"error", "message", "detail", "details"} {
			value, ok := payload[key]
			if !ok || value == nil {
				continue
			}
			msg := compactMessage(fmt.Sprint(value), 200)
			if msg != "" {
				return msg
			}
		}
	}

	return compactMessage(string(body), 200)
}

func compactMessage(input string, maxLen int) string {
	normalized := strings.Join(strings.Fields(strings.TrimSpace(input)), " ")
	if maxLen <= 0 || len(normalized) <= maxLen {
		return normalized
	}
	if maxLen <= 3 {
		return normalized[:maxLen]
	}
	return normalized[:maxLen-3] + "..."
}

func defaultOpenAPIReportPath() string {
	fileName := fmt.Sprintf("apictl-openapi-report-%d.json", time.Now().UTC().UnixNano())
	return filepath.Join(".", fileName)
}

func writeOpenAPIExecutionReport(path string, report openAPIExecutionReport) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("report file path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create report directory: %w", err)
	}

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal report: %w", err)
	}
	data = append(data, '\n')

	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write report file: %w", err)
	}
	return nil
}

func resolveScenarioStepBody(step scenario.Step, scenarioDir string) ([]byte, error) {
	if step.BodyFile == "" {
		return []byte(step.Body), nil
	}

	bodyPath := step.BodyFile
	if !filepath.IsAbs(bodyPath) {
		bodyPath = filepath.Join(scenarioDir, bodyPath)
	}

	bodyBytes, err := os.ReadFile(bodyPath)
	if err != nil {
		return nil, fmt.Errorf("read body file %q: %w", bodyPath, err)
	}

	return bodyBytes, nil
}

func resolveConfigPath(flagPath string) (string, error) {
	if strings.TrimSpace(flagPath) != "" {
		return flagPath, nil
	}
	if envPath := strings.TrimSpace(os.Getenv("APICTL_CONFIG")); envPath != "" {
		return envPath, nil
	}
	return config.DefaultPath()
}

func cloneStringMap(input map[string]string) map[string]string {
	cloned := map[string]string{}
	mergeStringMap(cloned, input)
	return cloned
}

func mergeStringMap(dst, src map[string]string) {
	for k, v := range src {
		dst[k] = v
	}
}

func parseKeyValueSlice(items []string) (map[string]string, error) {
	parsed := map[string]string{}
	for _, item := range items {
		parts := strings.SplitN(item, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("expected key=value, got %q", item)
		}
		key := strings.TrimSpace(parts[0])
		if key == "" {
			return nil, fmt.Errorf("empty key in %q", item)
		}
		parsed[key] = strings.TrimSpace(parts[1])
	}
	return parsed, nil
}

func normalizeArgsForFlagSet(args []string, positionalCount int) []string {
	if positionalCount <= 0 || len(args) < positionalCount {
		return args
	}

	for i := 0; i < positionalCount; i++ {
		if strings.HasPrefix(args[i], "-") {
			return args
		}
	}

	reordered := make([]string, 0, len(args))
	reordered = append(reordered, args[positionalCount:]...)
	reordered = append(reordered, args[:positionalCount]...)
	return reordered
}

func findHeaderInsensitive(headers map[string]string, target string) (string, bool) {
	for key, value := range headers {
		if strings.EqualFold(key, target) {
			return value, true
		}
	}
	return "", false
}

func sortedHeaderLines(headers map[string][]string) []string {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, fmt.Sprintf("%s: %s", key, strings.Join(headers[key], ", ")))
	}
	return lines
}

func prettyJSON(input []byte) (string, bool) {
	if !json.Valid(input) {
		return "", false
	}

	var buf bytes.Buffer
	if err := json.Indent(&buf, input, "", "  "); err != nil {
		return "", false
	}
	return buf.String(), true
}

func usagef(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errUsage, fmt.Sprintf(format, args...))
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "apictl: lightweight, agnostic API endpoint testing CLI")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  apictl request [flags] METHOD PATH")
	fmt.Fprintln(w, "  apictl profile set [flags] NAME")
	fmt.Fprintln(w, "  apictl profile use [flags] NAME")
	fmt.Fprintln(w, "  apictl profile list [flags]")
	fmt.Fprintln(w, "  apictl profile show [flags] [NAME]")
	fmt.Fprintln(w, "  apictl profile delete [flags] NAME")
	fmt.Fprintln(w, "  apictl scenario run [flags] FILE")
	fmt.Fprintln(w, "  apictl openapi run [flags] SPEC_FILE")
	fmt.Fprintln(w, "  apictl openapi run BASE_URL SPEC_FILE")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintln(w, "  apictl profile set local --base-url http://localhost:8080 --header X-API-KEY=secret")
	fmt.Fprintln(w, "  apictl request --profile local --expect-status 200 GET /health")
	fmt.Fprintln(w, "  apictl request --base-url https://httpbin.org --query user=42 GET /anything")
	fmt.Fprintln(w, "  apictl openapi run --base-url http://localhost:8080 ./docs/swagger.yaml")
	fmt.Fprintln(w, "  apictl openapi run http://localhost:8080 ./docs/swagger.yaml")
	fmt.Fprintln(w, "  apictl openapi run --base-url http://localhost:8080 --report-file ./report.json ./docs/swagger.yaml")
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	if s == nil {
		return ""
	}
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}
