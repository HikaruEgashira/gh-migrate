package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/HikaruEgashira/gh-migrate/packages/migration"
	"github.com/HikaruEgashira/gh-migrate/packages/tui"
	"github.com/spf13/cobra"
)

var promptCmd = &cobra.Command{
	Use:   "prompt <text>",
	Short: "Execute Claude Code with a prompt and create a PR",
	Long: `Execute Claude Code with the provided prompt and create a PR.

The PR title is "[gh-migrate] claude: " followed by the prompt text.
The body includes the agent response when available and the prompt itself.
Relative prompt and template paths are resolved inside the fresh clone.

Examples:
  gh migrate prompt "Add SECURITY.md" --repo owner/repo
  gh migrate prompt "Translate README to English" --repo org/repo1,org/repo2
  gh migrate prompt --prompt-file "$PWD/.claude/commands/add-gitignore.md" --repo owner/repo`,
	Args: cobra.MaximumNArgs(1),
	RunE: runPrompt,
}

func init() {
	rootCmd.AddCommand(promptCmd)

	promptCmd.Flags().StringP("repo", "r", "", "Specify repository name (multiple repositories can be specified with comma separation)")
	promptCmd.MarkFlagRequired("repo")
	promptCmd.Flags().BoolP("force", "f", false, "Compatibility flag. The repository work directory is always deleted and cloned again")
	promptCmd.Flags().String("open", "", "Open the created PR in the browser")
	promptCmd.Flags().String("with-dev", "", "Open the created PR in github.dev")
	promptCmd.Flags().StringP("workpath", "w", "", "Specify the path of the working directory")
	promptCmd.Flags().String("prompt-file", "", "Read prompt from file (supports .claude/commands/*.md)")
	promptCmd.Flags().Bool("auto-approve", false, "Auto-approve permission requests from Claude Code")
	promptCmd.Flags().String("template", "", "Path to a local PR template file (overrides repository template)")
}

func runPrompt(cmd *cobra.Command, args []string) error {
	// プロンプトテキストの取得
	var promptText string
	if len(args) == 1 {
		promptText = args[0]
	}

	promptFile, _ := cmd.Flags().GetString("prompt-file")
	if promptText == "" && promptFile == "" {
		return fmt.Errorf("either <text> argument or --prompt-file must be provided")
	}

	// オプションの構築
	repo, _ := cmd.Flags().GetString("repo")
	repos := strings.Split(repo, ",")

	workPath, _ := cmd.Flags().GetString("workpath")
	force, _ := cmd.Flags().GetBool("force")
	open, _ := cmd.Flags().GetString("open")
	withDev, _ := cmd.Flags().GetString("with-dev")
	autoApprove, _ := cmd.Flags().GetBool("auto-approve")
	template, _ := cmd.Flags().GetString("template")

	currentPath, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get current directory: %w", err)
	}
	cmd.SilenceUsage = true

	ui := tui.Init("gh-migrate prompt")
	defer ui.Done()

	ui.Status(fmt.Sprintf("processing %d repo(s)", len(repos)))

	var wg sync.WaitGroup
	errs := make([]error, len(repos))

	for i, r := range repos {
		wg.Add(1)
		go func(i int, r string) {
			defer wg.Done()

			opts := migration.MigrationOptions{
				Repo:        r,
				WorkPath:    workPath,
				Force:       force,
				Open:        open != "",
				WithDev:     withDev != "",
				Mode:        migration.ModePrompt,
				Prompt:      promptText,
				PromptFile:  promptFile,
				AutoApprove: autoApprove,
				Template:    template,
				CurrentPath: currentPath,
			}

			if err := migration.ExecuteMigration(opts, ui); err != nil {
				errs[i] = fmt.Errorf("%s: %w", r, err)
			}
		}(i, r)
	}

	wg.Wait()
	return errors.Join(errs...)
}
