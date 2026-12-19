package app

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
)

type sshJumpDraft struct {
	host string
	user string
	port string
}

// editSSHJump keeps values the fields cannot round-trip in their original form.
func editSSHJump(value string) ([]*sshJumpDraft, string) {
	if value == "" {
		return nil, ""
	}
	var hops []*sshJumpDraft
	for hop := range strings.SplitSeq(value, ",") {
		user, host, hasUser := strings.Cut(hop, "@")
		if !hasUser {
			user, host = "", user
		}
		d := &sshJumpDraft{host: host, user: user}
		if host, port, err := net.SplitHostPort(host); err == nil {
			d.host, d.port = host, port
		}
		if encoded, err := d.argument(); err != nil || encoded != hop {
			return nil, value
		}
		hops = append(hops, d)
	}
	return hops, ""
}

func (d *sshJumpDraft) argument() (string, error) {
	host, user, port := strings.TrimSpace(d.host), strings.TrimSpace(d.user), strings.TrimSpace(d.port)
	if host == "" {
		return "", errors.New("Enter a host or SSH config alias.")
	}
	if strings.HasPrefix(host, "-") || strings.EqualFold(host, "none") ||
		strings.ContainsAny(host, "@,/\\") || strings.ContainsFunc(host, unicode.IsSpace) {
		return "", errors.New("Enter a hostname, IP address, or SSH config alias in Host.")
	}
	if strings.ContainsAny(host, ":[]") {
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			host = host[1 : len(host)-1]
		}
		if addr, err := netip.ParseAddr(host); err != nil || !addr.Is6() {
			return "", errors.New("Enter the port separately from the host.")
		}
		host = "[" + host + "]"
	}
	if strings.ContainsAny(user, "@,:/\\[]") || strings.ContainsFunc(user, unicode.IsSpace) {
		return "", errors.New("Enter only the SSH username in User.")
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || strings.HasPrefix(port, "+") || n < 1 || n > 65535 {
			return "", errors.New("Enter a port from 1 to 65535.")
		}
		host += ":" + port
	}
	if user != "" {
		host = user + "@" + host
	}
	return host, nil
}

func (d *sshDraft) jumpValue() (string, error) {
	if d.jumpRaw != "" {
		return d.jumpRaw, nil
	}
	hops := make([]string, 0, len(d.hops))
	for i, hop := range d.hops {
		value, err := hop.argument()
		if err != nil {
			return "", fmt.Errorf("jump host %d: %w", i+1, err)
		}
		hops = append(hops, value)
	}
	return strings.Join(hops, ","), nil
}

func (d *sshDraft) jumpChoices(saved []sshConnection) ([]string, map[string]sshJumpDraft) {
	if !d.jumpConfigLoaded {
		d.jumpConfigLoaded = true
		if home, err := os.UserHomeDir(); err == nil {
			d.jumpAliases, _ = readSSHConfig(filepath.Join(home, ".ssh"))
		}
	}
	var labels []string
	choices := make(map[string]sshJumpDraft)
	add := func(source, name string, hop sshJumpDraft) {
		endpoint, err := hop.argument()
		if err != nil {
			return
		}
		label := source + " · " + endpoint
		if name != "" && name != endpoint {
			label = source + " · " + name + " (" + endpoint + ")"
		}
		if _, exists := choices[label]; !exists {
			labels = append(labels, label)
			choices[label] = hop
		}
	}
	for _, conn := range saved {
		if conn.ID != "" && conn.ID == d.ID {
			continue
		}
		hop := sshJumpDraft{host: conn.Alias}
		if conn.Alias == "" {
			hop.host, hop.user = conn.Host, conn.User
			if conn.Port > 0 && conn.Port != 22 {
				hop.port = strconv.Itoa(conn.Port)
			}
		}
		add("Saved", conn.Name, hop)
	}
	for _, host := range d.jumpAliases {
		add("SSH config", "", sshJumpDraft{host: host.Alias})
	}
	return labels, choices
}

func (d *sshDraft) jumpSettings(c *ui.Context, k *colors, saved []sshConnection) {
	ui.Column(c.Key("jump-settings")).Gap(8).Children(func() {
		ui.Text(c, "Jump hosts (ProxyJump)").FontSize(12).FontWeight(600).TextColor(k.text)
		if d.jumpRaw != "" {
			ui.Text(c, "Saved ProxyJump value").FontSize(12).TextColor(k.textMuted)
			ui.Text(c, d.jumpRaw).FontSize(12).TextColor(k.text)
			if ui.Button(c, "Replace with jump hosts").Clicked() {
				d.jumpRaw = ""
				d.hops = []*sshJumpDraft{{}}
			}
			return
		}
		ui.Text(c, "ShellGrip connects through jump hosts in the order shown. Leave the list empty to use OpenSSH settings.").
			FontSize(11.5).TextColor(k.textMuted)
		remove := -1
		for i, hop := range d.hops {
			ui.Column(c.Key(hop)).Gap(6).Padding(10).Radius(8).Background(k.panel).Children(func() {
				name := fmt.Sprintf("Jump host %d", i+1)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, name).FontSize(12).FontWeight(600).TextColor(k.text).Grow(1)
					if ui.Button(c, "Remove").Label("Remove " + strings.ToLower(name)).Clicked() {
						remove = i
					}
				})
				field := func(label, hint string, value *string, width float32) {
					ui.Column(c).Gap(4).Grow(width).MinWidth(0).Children(func() {
						ui.Text(c, label).FontSize(12).TextColor(k.textMuted)
						ui.TextInput(c, value).Label(name + " " + label).FontSize(12.5).Placeholder(hint)
					})
				}
				ui.Row(c).Gap(8).Children(func() {
					field("Host or SSH alias", "bastion.example.com", &hop.host, 2)
					field("User (optional)", "ops", &hop.user, 1)
					field("Port (optional)", "SSH default", &hop.port, 1)
				})
				if d.checkHops {
					if _, err := hop.argument(); err != nil {
						ui.Text(c, err.Error()).FontSize(11.5).TextColor(k.text)
					}
				}
			})
		}
		if remove >= 0 {
			d.hops = slices.Delete(d.hops, remove, remove+1)
			d.err = ""
		}
		if ui.Button(c, "Add jump host").Clicked() {
			d.hops = append(d.hops, &sshJumpDraft{})
		}
		labels, choices := d.jumpChoices(saved)
		if len(labels) > 0 {
			choice := "Choose a saved connection or SSH alias"
			if ui.Select(c.Key("jump-source"), &choice, labels).Changed() {
				if hop, ok := choices[choice]; ok {
					d.hops = append(d.hops, &hop)
				}
			}
		}
	})
}
