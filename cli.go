package retaexport

import (
	"fmt"
	"strings"
)

const (
	// ExitOK indicates successful execution.
	ExitOK = 0
	// ExitFailure indicates runtime, config, or validation failure.
	ExitFailure = 1
	// ExitUsage indicates invalid CLI flags or arguments.
	ExitUsage = 2
)

// ErrorKind categorizes CLI and library failures.
type ErrorKind string

const (
	ErrKindUsage      ErrorKind = "usage"
	ErrKindValidation ErrorKind = "validation"
	ErrKindConfig     ErrorKind = "config"
	ErrKindSafety     ErrorKind = "safety"
	ErrKindIO         ErrorKind = "io"
	ErrKindEmpty      ErrorKind = "empty"
	ErrKindClipboard  ErrorKind = "clipboard"
)

// ExitCoder exposes a CLI exit code.
type ExitCoder interface {
	error
	ExitCode() int
}

// CLIError represents a structured error with an exit code.
type CLIError struct {
	Code     int
	Kind     ErrorKind
	Message  string
	Err      error
	Reported bool
}

func (e *CLIError) Error() string {
	if e.Message != "" && e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("exit code %d", e.Code)
}

// ExitCode returns the process exit status.
func (e *CLIError) ExitCode() int {
	return e.Code
}

// Unwrap returns the underlying error.
func (e *CLIError) Unwrap() error {
	return e.Err
}

func exitErr(code int, format string, a ...any) error {
	kind := ErrKindValidation
	if code == ExitUsage {
		kind = ErrKindUsage
	}
	return exitErrKind(code, kind, format, a...)
}

func exitErrKind(code int, kind ErrorKind, format string, a ...any) error {
	msg := ""
	if format != "" || len(a) > 0 {
		msg = fmt.Sprintf(format, a...)
	}
	return &CLIError{Code: code, Kind: kind, Message: msg}
}

func wrapErr(code int, err error, format string, a ...any) error {
	return wrapErrKind(code, ErrKindIO, err, format, a...)
}

func wrapErrKind(code int, kind ErrorKind, err error, format string, a ...any) error {
	msg := ""
	if format != "" || len(a) > 0 {
		msg = fmt.Sprintf(format, a...)
	}
	return &CLIError{Code: code, Kind: kind, Message: msg, Err: err}
}

type flagParser struct {
	boolFlags   map[string]*bool
	stringFlags map[string]*string
	stringLists map[string]*[]string
	aliases     map[string]string
}

func newFlagParser() *flagParser {
	return &flagParser{
		boolFlags:   make(map[string]*bool),
		stringFlags: make(map[string]*string),
		stringLists: make(map[string]*[]string),
		aliases:     make(map[string]string),
	}
}

func (p *flagParser) Bool(target *bool, name, short string) {
	p.boolFlags[name] = target
	if short != "" {
		p.aliases[short] = name
	}
}

func (p *flagParser) String(target *string, name, short string) {
	p.stringFlags[name] = target
	if short != "" {
		p.aliases[short] = name
	}
}

func (p *flagParser) StringSlice(target *[]string, name, short string) {
	p.stringLists[name] = target
	if short != "" {
		p.aliases[short] = name
	}
}

func (p *flagParser) assignFlagValue(canonical, label, inlineVal string, hasValue bool, args []string, idx int) (int, bool, error) {
	if sTarget, ok := p.stringFlags[canonical]; ok {
		if hasValue {
			*sTarget = inlineVal
			return idx, true, nil
		}
		if idx+1 >= len(args) {
			return idx, true, exitErr(2, "%s requires an argument", label)
		}
		*sTarget = args[idx+1]
		return idx + 1, true, nil
	}
	if listTarget, ok := p.stringLists[canonical]; ok {
		if hasValue {
			*listTarget = append(*listTarget, inlineVal)
			return idx, true, nil
		}
		if idx+1 >= len(args) {
			return idx, true, exitErr(2, "%s requires an argument", label)
		}
		*listTarget = append(*listTarget, args[idx+1])
		return idx + 1, true, nil
	}
	return idx, false, nil
}

func (p *flagParser) parseLongFlag(args []string, idx int) (int, error) {
	arg := args[idx]
	name := strings.TrimPrefix(arg, "--")
	inlineVal := ""
	hasValue := false
	if eqIdx := strings.IndexByte(name, '='); eqIdx >= 0 {
		inlineVal = name[eqIdx+1:]
		name = name[:eqIdx]
		hasValue = true
	}
	if bTarget, ok := p.boolFlags[name]; ok {
		if hasValue {
			return idx, exitErr(2, "flag --%s does not take a value", name)
		}
		*bTarget = true
		return idx, nil
	}
	nextIdx, isHandled, err := p.assignFlagValue(name, "flag --"+name, inlineVal, hasValue, args, idx)
	if isHandled || err != nil {
		return nextIdx, err
	}
	return idx, exitErr(2, "unknown option: %s", arg)
}

func (p *flagParser) parseShortFlag(args []string, idx int) (int, error) {
	arg := args[idx]
	short := strings.TrimPrefix(arg, "-")
	inlineVal := ""
	hasValue := false
	if eqIdx := strings.IndexByte(short, '='); eqIdx >= 0 {
		inlineVal = short[eqIdx+1:]
		short = short[:eqIdx]
		hasValue = true
	}
	canonical, hasAlias := p.aliases[short]
	if !hasAlias {
		return idx, exitErrKind(ExitUsage, ErrKindUsage, "unknown option: %s", arg)
	}
	if bTarget, ok := p.boolFlags[canonical]; ok {
		if hasValue {
			return idx, exitErrKind(ExitUsage, ErrKindUsage, "option -%s does not take a value", short)
		}
		*bTarget = true
		return idx, nil
	}
	nextIdx, isHandled, err := p.assignFlagValue(canonical, "option -"+short, inlineVal, hasValue, args, idx)
	if isHandled || err != nil {
		return nextIdx, err
	}
	return idx, exitErrKind(ExitUsage, ErrKindUsage, "unknown option: %s", arg)
}

func (p *flagParser) Parse(args []string) ([]string, error) {
	var positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "--") {
			nextIdx, err := p.parseLongFlag(args, i)
			if err != nil {
				return nil, err
			}
			i = nextIdx
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			nextIdx, err := p.parseShortFlag(args, i)
			if err != nil {
				return nil, err
			}
			i = nextIdx
			continue
		}
		positional = append(positional, arg)
	}
	return positional, nil
}
