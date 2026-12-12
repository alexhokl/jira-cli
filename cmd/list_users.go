package cmd

import (
	"fmt"

	"github.com/alexhokl/helper/inthelper"
	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/alexhokl/jira-cli/swagger"
)

type listUsersOptions struct {
	maxResults int32
	state      string
	kind       string
	format     string
}

var listUsersOpts = listUsersOptions{}

var listUsersCmd = &cobra.Command{
	Use:     "users",
	Aliases: []string{"user"},
	Short:   "List all users",
	Long: `List all users in the Jira instance.

Returns active users, inactive users, and previously deleted users that have an Atlassian account.

Examples:
  # List all users
  jira-cli list users

  # List only active users
  jira-cli list users --state active

  # List only inactive users
  jira-cli list users --state inactive

  # List only regular Atlassian users
  jira-cli list users --kind atlassian

  # List only app/service accounts
  jira-cli list users --kind app

  # Combine filters
  jira-cli list users --state active --kind atlassian

  # List first 100 users
  jira-cli list users --limit 100`,
	RunE: runListUsers,
}

func init() {
	listCmd.AddCommand(listUsersCmd)

	flags := listUsersCmd.Flags()
	flags.Int32Var(&listUsersOpts.maxResults, "limit", 0, "Maximum number of results to return (0 for all)")
	flags.StringVarP(&listUsersOpts.state, "state", "s", "", "Filter by user state (active, inactive)")
	flags.StringVarP(&listUsersOpts.kind, "kind", "k", "", "Filter by account type (atlassian, app, customer)")
	flags.StringVar(&listUsersOpts.format, "format", "table", "Output format: table or json")
}

func runListUsers(_ *cobra.Command, _ []string) error {
	client := newClient()
	ctx := getAuthContext()

	// Validate state filter
	var filterActive *bool
	if listUsersOpts.state != "" {
		switch listUsersOpts.state {
		case "active":
			active := true
			filterActive = &active
		case "inactive":
			active := false
			filterActive = &active
		default:
			return fmt.Errorf("invalid state: %s (must be 'active' or 'inactive')", listUsersOpts.state)
		}
	}

	// Validate kind filter
	var filterKind string
	if listUsersOpts.kind != "" {
		switch listUsersOpts.kind {
		case "atlassian", "app", "customer":
			filterKind = listUsersOpts.kind
		default:
			return fmt.Errorf("invalid kind: %s (must be 'atlassian', 'app', or 'customer')", listUsersOpts.kind)
		}
	}

	var allUsers []swagger.User
	var startAt int32 = 0
	const pageSize int32 = 100

	for {
		result, _, err := client.UsersAPI.GetAllUsers(ctx).
			StartAt(startAt).
			MaxResults(pageSize).
			Execute()
		if err != nil {
			return wrapAPIError(err)
		}

		// Filter users
		for _, user := range result {
			if filterActive != nil && user.GetActive() != *filterActive {
				continue
			}
			if filterKind != "" && user.GetAccountType() != filterKind {
				continue
			}
			allUsers = append(allUsers, user)
		}

		// If user specified a limit, stop when we have enough
		if listUsersOpts.maxResults > 0 && len(allUsers) >= int(listUsersOpts.maxResults) {
			allUsers = allUsers[:listUsersOpts.maxResults]
			break
		}

		// If we got fewer results than requested, we've reached the end
		if len(result) < int(pageSize) {
			break
		}

		startAt, err = inthelper.ToInt32(int(startAt) + len(result))
		if err != nil {
			return fmt.Errorf("unable to page users: %w", err)
		}
	}

	if len(allUsers) == 0 {
		fmt.Println("No users found")
		return nil
	}

	if listUsersOpts.format == "json" {
		var items []userOutput
		for _, user := range allUsers {
			items = append(items, userOutput{
				DisplayName: user.GetDisplayName(),
				Email:       user.GetEmailAddress(),
				AccountType: user.GetAccountType(),
				Active:      user.GetActive(),
			})
		}
		return printJSON(items)
	}

	printUsers(allUsers)
	return nil
}

type userOutput struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	AccountType string `json:"accountType"`
	Active      bool   `json:"active"`
}

func printUsers(users []swagger.User) {
	color.NoColor = noColor
	yellow := color.New(color.FgYellow).SprintFunc()
	cyan := color.New(color.FgCyan).SprintFunc()
	green := color.New(color.FgGreen).SprintFunc()
	red := color.New(color.FgRed).SprintFunc()

	for _, user := range users {
		displayName := user.GetDisplayName()
		email := user.GetEmailAddress()
		accountType := user.GetAccountType()
		active := user.GetActive()

		// Format status
		status := green("active")
		if !active {
			status = red("inactive")
		}

		// Format output
		output := yellow(displayName)
		if email != "" {
			output += fmt.Sprintf(" <%s>", cyan(email))
		}
		output += fmt.Sprintf(" [%s]", accountType)
		output += fmt.Sprintf(" (%s)", status)

		fmt.Println(output)
	}
}
