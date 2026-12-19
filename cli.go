package retaexport

import (
	"fmt"
	"strings"
)

// ExitCoder exposes a CLI exit code.
type ExitCoder interface {
	error
	ExitCode() int
}

type exitError struct {
	code int
	msg  string
	err  error
}

func (e *exitError) Error() string {
	if e.msg != "" {
		return e.msg
	}
	if e.err != nil {
		return e.err.Error()
	}
	return fmt.Sprintf("exit code %d", e.code)
}

func (e *exitError) ExitCode() int {
	return e.code
}

func (e *exitError) Unwrap() error {
	return e.err
}

func exitErr(code int, format string, a ...any) error {
	msg := ""
	if format != "" || len(a) > 0 {
		msg = fmt.Sprintf(format, a...)
	}
	return &exitError{code: code, msg: msg}
}

func wrapErr(code int, err error, format string, a ...any) error {
	msg := ""
	if format != "" || len(a) > 0 {
		msg = fmt.Sprintf(format, a...)
	}
	return &exitError{code: code, msg: msg, err: err}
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
	canonical, hasAlias := p.aliases[short]
	if !hasAlias {
		canonical = short
	}
	if bTarget, ok := p.boolFlags[canonical]; ok {
		*bTarget = true
		return idx, nil
	}
	nextIdx, isHandled, err := p.assignFlagValue(canonical, "option "+arg, "", false, args, idx)
	if isHandled || err != nil {
		return nextIdx, err
	}
	return idx, exitErr(2, "unknown option: %s", arg)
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
