package scripts

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

// Exec executes a command or script file.
// If the argument is an existing file path, it executes as a shell script.
// Otherwise, it executes as a shell command.
// Script paths resolve from currentPath. Both forms run in workPath.
func Exec(cmdOption string, titleTemplate *string, bodyTemplate *string, currentPath string, workPath string) error {
	// Check if the argument is a file path
	var scriptPath string
	if filepath.IsAbs(cmdOption) {
		scriptPath = cmdOption
	} else {
		scriptPath = filepath.Join(currentPath, cmdOption)
	}

	if _, err := os.Stat(scriptPath); err == nil {
		// File exists, execute as script
		return execScript(scriptPath, cmdOption, titleTemplate, bodyTemplate, workPath)
	}

	// Not a file, execute as command
	return execCommand(cmdOption, titleTemplate, bodyTemplate, workPath)
}

func execCommand(cmdOption string, titleTemplate *string, bodyTemplate *string, workPath string) error {
	*titleTemplate = *titleTemplate + " run " + cmdOption
	*bodyTemplate = *bodyTemplate + "\n" + cmdOption

	cmd := exec.Command("sh", "-c", cmdOption)
	cmd.Dir = workPath
	runOutput, err := cmd.CombinedOutput()
	if err != nil {
		return err
	}
	log.Printf("INFO: %s", string(runOutput))
	return nil
}

func execScript(scriptPath string, scriptName string, titleTemplate *string, bodyTemplate *string, workPath string) error {
	scriptContent, err := os.ReadFile(scriptPath)
	if err != nil {
		return err
	}

	*titleTemplate = *titleTemplate + " run " + scriptName
	*bodyTemplate = *bodyTemplate + "\n" + "```sh\n" + string(scriptContent) + "\n```"

	cmd := exec.Command("sh", scriptPath)
	cmd.Dir = workPath
	runOutput, err := cmd.CombinedOutput()
	if err != nil {
		return err
	}
	log.Printf("INFO: %s", string(runOutput))
	return nil
}
