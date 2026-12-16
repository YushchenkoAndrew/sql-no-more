package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

// PasswordSource is what the password is read from. It is given by the caller,
// so a test needs no terminal, no file and no environment.
type PasswordSource struct {
	Getenv   func(name string) string
	ReadFile func(path string) ([]byte, error)
	Stdin    io.Reader
	// Terminal says that there is a person to ask.
	Terminal bool
	// Prompt asks for the password without showing it; label says for what.
	Prompt func(label string) (string, error)
}

// GatherPassword puts the password in the spec, from the first source that has
// one:
//
//  1. --password / -W, --password-stdin, --password-file or --password-env
//     (only one of them): what the command line says is stronger than a file,
//  2. the password of the config file (already in the spec),
//  3. the prompt, when the spec needs one and there is a person to ask.
//
// The password of --password is used exactly as it was typed: nothing is trimmed,
// decoded or changed. Escaping for a URL is done once, when the URL is made.
//
// The errors name the source (the variable, the file), never the password.
func GatherPassword(spec *Spec, connect Connect, source PasswordSource) error {
	explicit := 0

	for _, set := range []bool{connect.PasswordGiven, connect.PasswordStdin, connect.PasswordFile != "", connect.PasswordEnv != ""} {
		if set {
			explicit++
		}
	}

	if explicit > 1 {
		return errors.New("choose one of --password, --password-stdin, --password-file and --password-env")
	}

	if connect.PasswordGiven && connect.NoPassword {
		return errors.New("--password and --no-password say the opposite")
	}

	if explicit == 1 && spec.Named != nil {
		return errors.New("the password of a named connection is in its config: --password, --password-env, --password-file and --password-stdin need a driver")
	}

	switch {
	case connect.PasswordGiven:
		spec.Password, spec.PasswordSet = connect.Password, true
	case connect.PasswordStdin:
		password, err := firstLine(source.Stdin)
		if err != nil {
			return fmt.Errorf("reading the password from the standard input: %w", err)
		}

		spec.Password, spec.PasswordSet = password, true
	case connect.PasswordFile != "":
		data, err := source.ReadFile(connect.PasswordFile)
		if err != nil {
			return fmt.Errorf("reading the password file %q: %w", connect.PasswordFile, err)
		}

		spec.Password, spec.PasswordSet = strings.TrimRight(strings.SplitN(string(data), "\n", 2)[0], "\r"), true
	case connect.PasswordEnv != "":
		value := source.Getenv(connect.PasswordEnv)
		if value == "" {
			return fmt.Errorf("the environment variable %s is not set (or is empty)", connect.PasswordEnv)
		}

		spec.Password, spec.PasswordSet = value, true
	}

	if spec.NeedsPassword(connect) && source.Terminal && source.Prompt != nil {
		password, err := source.Prompt(fmt.Sprintf("Password for %s@%s: ", spec.User, spec.Host))
		if err != nil {
			return fmt.Errorf("reading the password: %w", err)
		}

		// An empty answer is no password: the server decides if that is enough.
		spec.Password, spec.PasswordSet = password, true
	}

	return nil
}

func firstLine(reader io.Reader) (string, error) {
	if reader == nil {
		return "", errors.New("there is no input")
	}

	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}

	return strings.TrimRight(line, "\r\n"), nil
}
