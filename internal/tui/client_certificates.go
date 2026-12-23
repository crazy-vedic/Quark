package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

const (
	clientCertHostField = iota
	clientCertTypeField
	clientCertFileField
	clientCertKeyFileField
	clientCertCAFileField
	clientCertPasswordField
	clientCertFieldCount
)

// clientCertEditor is the client certificate modal: the configured certificates
// and the form that adds or edits one. Model holds one as m.certs.
type clientCertEditor struct {
	items   []config.ClientCertificate
	cursor  int
	editing bool
	field   int // the focused form field, a clientCert*Field constant
	errMsg  string

	host, file, kind, keyFile, caFile, password textinput.Model
}

// input returns the focused form field.
func (e *clientCertEditor) input() *textinput.Model {
	switch e.field {
	case clientCertHostField:
		return &e.host
	case clientCertTypeField:
		return &e.kind
	case clientCertFileField:
		return &e.file
	case clientCertKeyFileField:
		return &e.keyFile
	case clientCertCAFileField:
		return &e.caFile
	case clientCertPasswordField:
		return &e.password
	}
	return nil
}

func (e *clientCertEditor) blur() {
	e.host.Blur()
	e.kind.Blur()
	e.file.Blur()
	e.keyFile.Blur()
	e.caFile.Blur()
	e.password.Blur()
}

// moveField focuses the form field step places away, wrapping around.
func (e *clientCertEditor) moveField(step int) {
	e.field = (e.field + step + clientCertFieldCount) % clientCertFieldCount
	e.blur()
	if input := e.input(); input != nil {
		input.Focus()
	}
}

func (e clientCertEditor) endEdit() clientCertEditor {
	e.editing = false
	e.errMsg = ""
	e.blur()
	return e
}

func (m Model) openClientCertModal() Model {
	m.mode = clientCertMode
	m.certs.items = append([]config.ClientCertificate(nil), m.cfg.HTTP.ClientCertificates...)
	m.certs.cursor = 0
	m.certs.editing = false
	m.certs.errMsg = ""
	return m
}

func (m Model) closeClientCertModal() Model {
	m.mode = normalMode
	m.certs = m.certs.endEdit()
	return m
}

func (m Model) handleClientCertKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	action, ok := m.resolver.Resolve(keybindings.ModeCertificate, keybindings.PaneSidebar, msg)
	if !ok {
		if m.certs.editing {
			return m.updateClientCertInput(msg)
		}
		return m, nil
	}
	if m.certs.editing {
		switch action {
		case "close":
			return m.cancelClientCertEdit(), nil
		case "next_field":
			m.certs.moveField(1)
			return m, nil
		case "prev_field":
			m.certs.moveField(-1)
			return m, nil
		case "save":
			return m.saveClientCert()
		default:
			return m.updateClientCertInput(msg)
		}
	}
	switch action {
	case "close":
		return m.closeClientCertModal(), nil
	case "navigate_down":
		if m.certs.cursor < len(m.certs.items)-1 {
			m.certs.cursor++
		}
	case "navigate_up":
		if m.certs.cursor > 0 {
			m.certs.cursor--
		}
	case "add":
		return m.beginClientCertEdit(-1), nil
	case "edit":
		if len(m.certs.items) > 0 {
			return m.beginClientCertEdit(m.certs.cursor), nil
		}
	case "delete":
		return m.deleteClientCert()
	}
	return m, nil
}

// clientCertPlaceholders returns the example paths for the certificate, key
// and CA fields, written in the path style of goos (a runtime.GOOS value).
func clientCertPlaceholders(goos string) (file, key, ca string) {
	if goos == "windows" {
		return `C:\path\client.p12 or client.pem`,
			`C:\path\client-key.pem (PEM)`,
			`C:\path\ca.pem (optional)`
	}
	return "/path/to/client.p12 or client.pem",
		"/path/to/client-key.pem (PEM)",
		"/path/to/ca.pem (optional)"
}

func (m Model) beginClientCertEdit(index int) Model {
	m.certs.editing = true
	m.certs.field = clientCertHostField
	m.certs.errMsg = ""
	m.certs.host = textinput.New()
	m.certs.host.Placeholder = "api.example.com"
	m.certs.host.CharLimit = 253
	m.certs.kind = textinput.New()
	m.certs.kind.Placeholder = "P12 or PEM"
	m.certs.kind.CharLimit = 8
	certFileHint, certKeyHint, certCAHint := clientCertPlaceholders(m.goos)
	m.certs.file = textinput.New()
	m.certs.file.Placeholder = certFileHint
	m.certs.file.CharLimit = 2048
	m.certs.keyFile = textinput.New()
	m.certs.keyFile.Placeholder = certKeyHint
	m.certs.keyFile.CharLimit = 2048
	m.certs.caFile = textinput.New()
	m.certs.caFile.Placeholder = certCAHint
	m.certs.caFile.CharLimit = 2048
	m.certs.password = textinput.New()
	m.certs.password.EchoMode = textinput.EchoPassword
	m.certs.password.CharLimit = 512
	m.styleInputs()
	if index >= 0 && index < len(m.certs.items) {
		cert := m.certs.items[index]
		m.certs.host.SetValue(cert.Host)
		m.certs.kind.SetValue(cert.Type)
		m.certs.file.SetValue(cert.File)
		m.certs.keyFile.SetValue(cert.KeyFile)
		m.certs.caFile.SetValue(cert.CAFile)
		m.certs.password.SetValue(cert.Password)
	}
	m.certs.host.Focus()
	return m
}

func (m Model) cancelClientCertEdit() Model {
	m.certs = m.certs.endEdit()
	return m
}

func (m Model) updateClientCertInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	if input := m.certs.input(); input != nil {
		*input, cmd = input.Update(msg)
	}
	return m, cmd
}

func (m Model) saveClientCert() (tea.Model, tea.Cmd) {
	host := strings.ToLower(strings.TrimSpace(m.certs.host.Value()))
	file := strings.TrimSpace(m.certs.file.Value())
	certType := strings.ToUpper(strings.TrimSpace(m.certs.kind.Value()))
	keyFile := strings.TrimSpace(m.certs.keyFile.Value())
	caFile := strings.TrimSpace(m.certs.caFile.Value())
	password := m.certs.password.Value()
	if host == "" || (file == "" && caFile == "") {
		m.certs.errMsg = "Host and a certificate or CA file are required"
		return m, nil
	}
	if certType == "" && file != "" {
		lower := strings.ToLower(file)
		if strings.HasSuffix(lower, ".p12") || strings.HasSuffix(lower, ".pfx") {
			certType = "P12"
		} else {
			certType = "PEM"
		}
	}
	if certType != "" && certType != "P12" && certType != "PEM" {
		m.certs.errMsg = "Certificate type must be P12 or PEM"
		return m, nil
	}
	next := append([]config.ClientCertificate(nil), m.certs.items...)
	entry := config.ClientCertificate{
		Host:     host,
		File:     file,
		Type:     certType,
		KeyFile:  keyFile,
		CAFile:   caFile,
		Password: password,
	}
	updated := false
	for i := range next {
		if strings.EqualFold(next[i].Host, host) {
			next[i] = entry
			m.certs.cursor = i
			updated = true
			break
		}
	}
	if !updated {
		next = append(next, entry)
		m.certs.cursor = len(next) - 1
	}
	nextCfg := m.cfg
	nextCfg.HTTP.ClientCertificates = next
	if m.certificateManager != nil {
		if err := m.certificateManager.Reload(nextCfg); err != nil {
			m.certs.errMsg = fmt.Sprintf("Certificate failed: %v", err)
			return m, nil
		}
	}
	if err := config.SaveClientCertificates(m.configDir, next); err != nil {
		if m.certificateManager != nil {
			_ = m.certificateManager.Reload(m.cfg)
		}
		m.certs.errMsg = fmt.Sprintf("Save failed: %v", err)
		return m, nil
	}
	m.cfg = nextCfg
	m.cacheTextKeys()
	m.certs.items = next
	m.certs = m.certs.endEdit()
	m.statusSuccess = "Client certificate saved"
	return m, nil
}

func (m Model) deleteClientCert() (tea.Model, tea.Cmd) {
	if len(m.certs.items) == 0 || m.certs.cursor >= len(m.certs.items) {
		return m, nil
	}
	next := append([]config.ClientCertificate(nil), m.certs.items[:m.certs.cursor]...)
	next = append(next, m.certs.items[m.certs.cursor+1:]...)
	nextCfg := m.cfg
	nextCfg.HTTP.ClientCertificates = next
	if m.certificateManager != nil {
		if err := m.certificateManager.Reload(nextCfg); err != nil {
			m.certs.errMsg = fmt.Sprintf("Certificate reload failed: %v", err)
			return m, nil
		}
	}
	if err := config.SaveClientCertificates(m.configDir, next); err != nil {
		if m.certificateManager != nil {
			_ = m.certificateManager.Reload(m.cfg)
		}
		m.certs.errMsg = fmt.Sprintf("Save failed: %v", err)
		return m, nil
	}
	m.cfg = nextCfg
	m.cacheTextKeys()
	m.certs.items = next
	if m.certs.cursor >= len(next) && m.certs.cursor > 0 {
		m.certs.cursor--
	}
	m.statusSuccess = "Client certificate deleted"
	return m, nil
}

func (m Model) viewClientCertModal() string {
	var sb strings.Builder
	sb.WriteString(m.styles.titleStyle.Render("Client Certificates (mTLS)") + "\n\n")
	sb.WriteString(
		m.styles.mutedStyle.Render("Certificates are selected by request hostname.") + "\n\n",
	)
	if len(m.certs.items) == 0 {
		empty := "No certificates configured."
		if key := m.keyLabel(keybindings.ActionCertAdd); key != "" {
			empty += " Press " + key + " to add one."
		}
		sb.WriteString(m.styles.mutedStyle.Render(empty) + "\n")
	} else {
		for i, cert := range m.certs.items {
			cursor := "  "
			if i == m.certs.cursor {
				cursor = "▸ "
			}
			material := cert.File
			if material == "" {
				material = cert.CAFile
			}
			line := fmt.Sprintf("%s%-35s %-4s %s", cursor, cert.Host, cert.Type, material)
			if i == m.certs.cursor {
				sb.WriteString(lipgloss.NewStyle().Bold(true).Render(line) + "\n")
			} else {
				sb.WriteString(m.styles.mutedStyle.Render(line) + "\n")
			}
		}
	}
	if m.certs.editing {
		sb.WriteString("\n")
		sb.WriteString(m.styles.titleStyle.Render("Add / Edit Certificate"))
		sb.WriteString("\n")
		sb.WriteString("Host:     ")
		sb.WriteString(m.certs.host.View())
		sb.WriteString("\n")
		sb.WriteString("Type:     ")
		sb.WriteString(m.certs.kind.View())
		sb.WriteString("\n")
		sb.WriteString("Cert:     ")
		sb.WriteString(m.certs.file.View())
		sb.WriteString("\n")
		sb.WriteString("Key:      ")
		sb.WriteString(m.certs.keyFile.View())
		sb.WriteString("\n")
		sb.WriteString("CA:       ")
		sb.WriteString(m.certs.caFile.View())
		sb.WriteString("\n")
		sb.WriteString("Password: ")
		sb.WriteString(m.certs.password.View())
		sb.WriteString("\n")
		sb.WriteString(m.styles.mutedStyle.Render(m.renderHints([]hintItem{
			{Label: "next field", Actions: []string{"cert_next_field"}},
			{Label: "previous field", Actions: []string{"cert_prev_field"}},
			{Label: "save", Actions: []string{"cert_save"}},
			{Label: "cancel", Actions: []string{"cert_close"}},
		})))
		sb.WriteString("\n")
	}
	if m.certs.errMsg != "" {
		sb.WriteString("\n")
		sb.WriteString(m.styles.errorStyle.Render("✗ " + m.certs.errMsg))
		sb.WriteString("\n")
	}
	sb.WriteString("\n")
	sb.WriteString(m.styles.mutedStyle.Render(m.renderHints([]hintItem{
		{Label: "add", Actions: []string{"cert_add"}},
		{Label: "edit", Actions: []string{"cert_edit"}, IncludeAliases: true},
		{Label: "delete", Actions: []string{"cert_delete"}},
		{Label: "move", Actions: []string{"cert_up", "cert_down"}, IncludeAliases: true},
		{Label: "close", Actions: []string{"cert_close"}},
	})))
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.styles.accent).
		Padding(1, 2).
		Width(max(1, min(m.width-4, 110)))
	return lipgloss.Place(
		m.width,
		m.height,
		lipgloss.Center,
		lipgloss.Center,
		box.Render(sb.String()),
	)
}
