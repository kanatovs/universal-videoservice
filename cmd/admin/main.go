package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/config"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
	"github.com/kanatovs/universal-videoservice/internal/postgres"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

const usage = `Usage:
  admin project create --name "Demo platform"
  admin key create --project-id <prj_id> --name "Backend integration"
  admin key revoke --project-id <prj_id> --key-id <key_id>
  admin meeting open [--project-id <prj_id>] [--title "Demo meeting"] [--name "Organizer"] [--url <origin>]

DATABASE_URL is required. Commands return JSON on stdout.
The API key secret is returned only by key create; save it securely.
meeting open creates a demo meeting and prints links for the browser. The organizer
link works once, for 60 seconds. Without --project-id it also creates a project.
The links start with --url, then PUBLIC_URL, then http://127.0.0.1:8080.
`

var (
	errArguments     = errors.New("invalid administrative command arguments")
	errOrganizerName = errors.New("organizer name must contain 1 to 100 characters without control characters")
)

type services struct {
	projects *project.Service
	meetings *meeting.Service
	access   *access.Service
}

type command struct {
	kind      string
	name      string
	projectID string
	keyID     string
	title     string
	publicURL string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	cmd, err := parseCommand(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, usage)
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "Invalid command arguments.")
		fmt.Fprint(stderr, usage)
		return 2
	}
	databaseURL, err := config.LoadDatabaseURL()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if cmd.kind == "meeting open" {
		if cmd.publicURL, err = config.LoadPublicURL(cmd.publicURL); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		fmt.Fprintln(stderr, "Cannot configure database connection pool.")
		return 1
	}
	defer pool.Close()
	result, err := execute(ctx, services{
		projects: project.NewService(postgres.NewProjectStore(pool)),
		meetings: meeting.NewService(postgres.NewMeetingStore(pool)),
		access:   access.NewService(postgres.NewAccessStore(pool)),
	}, cmd)
	if err != nil {
		switch {
		case errors.Is(err, project.ErrInvalidName), errors.Is(err, project.ErrInvalidID), errors.Is(err, project.ErrNotFound),
			errors.Is(err, meeting.ErrInvalidTitle), errors.Is(err, meeting.ErrInvalidID), errors.Is(err, errOrganizerName):
			fmt.Fprintln(stderr, err)
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			fmt.Fprintln(stderr, "Administrative operation canceled or timed out.")
		default:
			fmt.Fprintln(stderr, "Administrative operation failed; check database availability and migrations.")
		}
		return 1
	}
	encoder := json.NewEncoder(stdout)
	if cmd.kind == "meeting open" {
		// People copy these links by hand.
		encoder.SetIndent("", "  ")
	}
	if err := encoder.Encode(result); err != nil {
		fmt.Fprintln(stderr, "Cannot write result; the operation may have completed and an issued secret cannot be recovered.")
		return 1
	}
	return 0
}

func parseCommand(args []string) (command, error) {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return command{}, flag.ErrHelp
	}
	if len(args) < 2 {
		return command{}, errArguments
	}
	cmd := command{kind: args[0] + " " + args[1]}
	flags := flag.NewFlagSet("admin", flag.ContinueOnError)
	// The default flag diagnostics may echo untrusted argument values.
	flags.SetOutput(io.Discard)
	switch cmd.kind {
	case "project create":
		flags.StringVar(&cmd.name, "name", "", "project name")
	case "key create":
		flags.StringVar(&cmd.projectID, "project-id", "", "project identifier")
		flags.StringVar(&cmd.name, "name", "", "key name")
	case "key revoke":
		flags.StringVar(&cmd.projectID, "project-id", "", "project identifier")
		flags.StringVar(&cmd.keyID, "key-id", "", "key identifier")
	case "meeting open":
		flags.StringVar(&cmd.projectID, "project-id", "", "project identifier")
		flags.StringVar(&cmd.title, "title", "Demo meeting", "meeting title")
		flags.StringVar(&cmd.name, "name", "Organizer", "organizer name")
		flags.StringVar(&cmd.publicURL, "url", "", "origin of the web client")
	default:
		return command{}, errArguments
	}
	if err := flags.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return command{}, flag.ErrHelp
		}
		return command{}, errArguments
	}
	if flags.NArg() != 0 {
		return command{}, errArguments
	}
	return cmd, nil
}

type projectOutput struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type keyOutput struct {
	ID        string     `json:"id"`
	ProjectID string     `json:"project_id"`
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"created_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

func execute(ctx context.Context, services services, cmd command) (any, error) {
	switch cmd.kind {
	case "project create":
		value, err := services.projects.CreateProject(ctx, cmd.name)
		if err != nil {
			return nil, err
		}
		return projectOutput{ID: value.ID, Name: value.Name, CreatedAt: value.CreatedAt.UTC()}, nil
	case "key create":
		issued, err := services.projects.IssueKey(ctx, cmd.projectID, cmd.name)
		if err != nil {
			return nil, err
		}
		return struct {
			keyOutput
			APIKey string `json:"api_key"`
		}{keyOutput: publicKey(issued.Key), APIKey: issued.Token}, nil
	case "key revoke":
		value, err := services.projects.RevokeKey(ctx, cmd.projectID, cmd.keyID)
		if err != nil {
			return nil, err
		}
		return publicKey(value), nil
	case "meeting open":
		return openMeeting(ctx, services, cmd)
	default:
		return nil, errArguments
	}
}

type openMeetingOutput struct {
	ProjectID     string `json:"project_id"`
	MeetingID     string `json:"meeting_id"`
	OrganizerLink string `json:"organizer_link"`
	GuestLink     string `json:"guest_link"`
}

// openMeeting does what an integrating backend does through the API.
func openMeeting(ctx context.Context, services services, cmd command) (openMeetingOutput, error) {
	if cmd.projectID == "" {
		created, err := services.projects.CreateProject(ctx, "Local demo")
		if err != nil {
			return openMeetingOutput{}, err
		}
		cmd.projectID = created.ID
	}
	created, err := services.meetings.Create(ctx, cmd.projectID, cmd.title)
	if err != nil {
		return openMeetingOutput{}, err
	}
	invitation, err := services.access.CreateInvitation(ctx, cmd.projectID, created.ID)
	if err != nil {
		return openMeetingOutput{}, err
	}
	// Last, because the ticket is valid for only 60 seconds.
	ticket, err := services.access.IssueOrganizer(ctx, access.OrganizerInput{
		ProjectID: cmd.projectID, MeetingID: created.ID, ExternalSubject: "local-demo", DisplayName: cmd.name,
	})
	if errors.Is(err, access.ErrInvalidInput) {
		return openMeetingOutput{}, errOrganizerName
	}
	if err != nil {
		return openMeetingOutput{}, err
	}
	return openMeetingOutput{
		ProjectID: cmd.projectID, MeetingID: created.ID,
		OrganizerLink: cmd.publicURL + "/#ticket=" + ticket.Token,
		GuestLink:     cmd.publicURL + "/#invitation=" + invitation.Token,
	}, nil
}

func publicKey(key project.APIKey) keyOutput {
	result := keyOutput{ID: key.ID, ProjectID: key.ProjectID, Name: key.Name, CreatedAt: key.CreatedAt.UTC()}
	if key.RevokedAt != nil {
		value := key.RevokedAt.UTC()
		result.RevokedAt = &value
	}
	return result
}
