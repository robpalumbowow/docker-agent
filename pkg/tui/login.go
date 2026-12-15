package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/docker/docker-agent/pkg/chatgpt"
	"github.com/docker/docker-agent/pkg/tui/components/notification"
	"github.com/docker/docker-agent/pkg/tui/core"
	"github.com/docker/docker-agent/pkg/tui/dialog"
)

// chatgptLoginFlow adapts *chatgpt.LoginSession to dialog.LoginFlow so the
// dialog package stays decoupled from concrete provider implementations.
type chatgptLoginFlow struct {
	session *chatgpt.LoginSession
}

func (f *chatgptLoginFlow) AuthURL() string {
	return f.session.AuthURL
}

func (f *chatgptLoginFlow) OpenBrowser(ctx context.Context) error {
	return f.session.OpenBrowser(ctx)
}

func (f *chatgptLoginFlow) Wait(ctx context.Context) (dialog.LoginOutcome, error) {
	result, err := f.session.Wait(ctx)
	if err != nil {
		return dialog.LoginOutcome{}, err
	}
	return dialog.LoginOutcome{
		AccountLabel: formatChatGPTAccountLabel(result.Email, result.Plan),
	}, nil
}

func (f *chatgptLoginFlow) Cancel() (dialog.LoginOutcome, bool) {
	result, committed := f.session.Cancel()
	if !committed || result == nil {
		return dialog.LoginOutcome{}, false
	}
	return dialog.LoginOutcome{
		AccountLabel: formatChatGPTAccountLabel(result.Email, result.Plan),
	}, true
}

func (f *chatgptLoginFlow) Close() error {
	return f.session.Close()
}

func formatChatGPTAccountLabel(email, plan string) string {
	email = strings.TrimSpace(email)
	plan = strings.TrimSpace(plan)
	switch {
	case email != "" && plan != "":
		return fmt.Sprintf("%s (%s)", email, plan)
	case email != "":
		return email
	case plan != "":
		return plan + " plan"
	default:
		return ""
	}
}

func chatgptProcessEnvOverrideActive() bool {
	return os.Getenv(chatgpt.TokenEnvVar) != "" || os.Getenv("DOCKER_AGENT_ENV_"+chatgpt.TokenEnvVar) != ""
}

func chatgptLoginStatus() dialog.LoginStatus {
	status := dialog.LoginStatus{
		EnvOverrideActive: chatgptProcessEnvOverrideActive(),
	}
	// LoadSnapshot reads the atomically persisted credentials file without
	// waiting on storeMu, so opening /login never blocks behind an in-flight
	// network token refresh.
	creds, err := chatgpt.LoadSnapshot()
	switch {
	case err == nil:
		status.SignedIn = true
		status.AccountLabel = formatChatGPTAccountLabel(creds.Email, creds.Plan)
	case !errors.Is(err, chatgpt.ErrNotLoggedIn):
		status.Corrupt = true
	}
	return status
}

// defaultLoginProviders returns the authentication providers currently
// supported by /login. Today only the existing legacy ChatGPT/Codex OAuth flow
// is implemented.
func defaultLoginProviders() []dialog.LoginProvider {
	return []dialog.LoginProvider{
		{
			ID:           chatgpt.ProviderName,
			Name:         "ChatGPT",
			CallbackNote: "Callback listens on http://localhost:1455/auth/callback on this host. Browser launch is optional, but in SSH or sandboxed sessions the browser completing sign-in must be able to reach localhost:1455 (for example via port forwarding).",
			EffectNote:   "Credentials are saved locally and take effect on the next request using the stored ChatGPT login (unless overridden by CHATGPT_OAUTH_TOKEN or a model's token_key).",
			Status:       chatgptLoginStatus,
			Start: func(ctx context.Context) (dialog.LoginFlow, error) {
				session, err := chatgpt.StartLogin(ctx)
				if err != nil {
					return nil, err
				}
				return &chatgptLoginFlow{session: session}, nil
			},
		},
	}
}

func (m *appModel) loginProviders() []dialog.LoginProvider {
	if m.loginProvidersFn != nil {
		return m.loginProvidersFn()
	}
	return defaultLoginProviders()
}

func (m *appModel) loginContext() context.Context {
	if m.loginCtx != nil {
		return m.loginCtx
	}
	return m.ctx()
}

func (m *appModel) handleOpenLoginDialog(providerArg string) (tea.Model, tea.Cmd) {
	if m.cassetteMode {
		return m, notification.InfoCmd("/login is disabled during session recording and cassette replay.")
	}
	if m.application.IsRemoteRuntime() {
		return m, notification.InfoCmd("/login only stores local credentials on this machine and cannot authenticate a remote runtime session.")
	}
	if m.dialogMgr.HasDialog(dialog.IsLoginDialog) {
		return m, nil
	}

	providers := m.loginProviders()
	if len(providers) == 0 {
		return m, notification.ErrorCmd("No interactive login providers are available.")
	}

	requested := strings.TrimSpace(providerArg)
	selected := providers[0]
	if requested != "" {
		found := false
		supported := make([]string, 0, len(providers))
		for _, p := range providers {
			supported = append(supported, p.ID)
			if strings.EqualFold(p.ID, requested) {
				selected = p
				found = true
			}
		}
		if !found {
			return m, notification.ErrorCmd(fmt.Sprintf(
				"Unsupported login provider %q (supported: %s)",
				requested,
				strings.Join(supported, ", "),
			))
		}
	}

	d := dialog.NewLoginDialog(m.loginContext(), selected, m.loginDialogOpts...)
	return m, core.CmdHandler(dialog.OpenDialogMsg{Model: d})
}
