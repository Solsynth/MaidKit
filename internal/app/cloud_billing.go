package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

const defaultPersonalityBaseURL = "https://api.solian.app/personality"

// billingUsage is one quota window's consumption: Used of Max, where a nil
// Max means no configured limit.
type billingUsage struct {
	Used float64
	Max  *float64
}

// billingPolicy is the signed-in account's PersonalityCore usage and
// billing policy, matching Flutter's BillingPolicy.
type billingPolicy struct {
	HourlyGolds billingUsage
	HourlyBits  billingUsage
	DailyGolds  billingUsage
	DailyBits   billingUsage
	Blacklisted bool
}

func parseBillingUsage(raw any) billingUsage {
	obj, ok := raw.(map[string]any)
	if !ok {
		return billingUsage{}
	}
	out := billingUsage{}
	if v, ok := obj["used"].(float64); ok {
		out.Used = v
	} else if str, ok := obj["used"].(string); ok {
		_, _ = fmt.Sscan(strings.TrimSpace(str), &out.Used)
	}
	if v, ok := obj["max"]; ok && v != nil {
		if f, ok := v.(float64); ok {
			out.Max = &f
		} else if str, ok := v.(string); ok && strings.TrimSpace(str) != "" {
			var f float64
			if _, err := fmt.Sscan(strings.TrimSpace(str), &f); err == nil {
				out.Max = &f
			}
		}
	}
	return out
}

func parseBillingPolicy(body []byte) (*billingPolicy, error) {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, errors.New("Invalid billing response.")
	}
	usage, _ := raw["usage"].(map[string]any)
	hourly, _ := usage["hourly_usage"].(map[string]any)
	daily, _ := usage["daily_usage"].(map[string]any)
	return &billingPolicy{
		HourlyGolds: parseBillingUsage(hourly["golds"]),
		HourlyBits:  parseBillingUsage(hourly["points"]),
		DailyGolds:  parseBillingUsage(daily["golds"]),
		DailyBits:   parseBillingUsage(daily["points"]),
		Blacklisted: raw["blacklisted"] == true,
	}, nil
}

func billingErrorMessage(body []byte, status int) string {
	var raw map[string]any
	if json.Unmarshal(body, &raw) == nil {
		if detail, ok := raw["detail"].(string); ok && detail != "" {
			return detail
		}
		if msg, ok := raw["message"].(string); ok && msg != "" {
			return msg
		}
		if errObj, ok := raw["error"].(map[string]any); ok {
			if msg, ok := errObj["message"].(string); ok && msg != "" {
				return msg
			}
		}
	}
	return fmt.Sprintf("Unable to load Personality billing (HTTP %d).", status)
}

func (c *cloudState) personalityURL(path string) string {
	base := c.personalityAPI
	if base == "" {
		base = defaultPersonalityBaseURL
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
}

// personalityRequest performs an authenticated request against the
// PersonalityCore API, surfacing its error message for non-2xx responses.
func (c *cloudState) personalityRequest(ctx context.Context, method, path string, wantBody bool) ([]byte, error) {
	token, err := c.auth.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, c.personalityURL(path), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	httpClient := c.auth.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New(billingErrorMessage(body, resp.StatusCode))
	}
	if !wantBody {
		return nil, nil
	}
	return body, nil
}

func (c *cloudState) refreshBilling() {
	if !c.auth.SignedIn() || c.billingBusy.Peek() {
		return
	}
	c.billingBusy.Set(true)
	c.billingError.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		body, err := c.personalityRequest(ctx, http.MethodGet, "billing/me", true)
		var policy *billingPolicy
		if err == nil {
			policy, err = parseBillingPolicy(body)
		}
		c.app.post(func() {
			c.billingBusy.Set(false)
			if err != nil {
				c.billingError.Set(err.Error())
				return
			}
			c.billing.Set(policy)
		})
	}()
}

func (c *cloudState) settleBilling() {
	if !c.auth.SignedIn() || c.billingSettleBusy.Peek() {
		return
	}
	c.billingSettleBusy.Set(true)
	c.billingError.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		_, err := c.personalityRequest(ctx, http.MethodPost, "billing/me/settle", false)
		c.app.post(func() {
			c.billingSettleBusy.Set(false)
			if err != nil {
				c.billingError.Set(err.Error())
				c.app.notify(iui.ToneDanger, err.Error())
				return
			}
			c.app.notify(iui.ToneSuccess, "Billing usage settled")
			c.refreshBilling()
		})
	}()
}

// --- Solar AI panel ---

func (a *App) cloudSolarBillingPanel() {
	c := a.cloud
	settingsPanel(iui.SmartToyIcon, "Solar Network AI", "PersonalityCore agent, billing usage and settlement for your Solarpass account.", func() {
		if c == nil {
			return
		}
		ui.Dynamic(func() {
			if !c.signedIn.Get() {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				a.personalityAgentRow()()
				ui.Dynamic(func() {
					if c.billingBusy.Get() && c.billing.Get() == nil {
						ui.Text("Loading billing usage…").Style(s.FontSize(12), s.TextColor(iui.Dim))
					}
					if msg := c.billingError.Get(); msg != "" {
						iui.Note(iui.ToneDanger, msg)
						iui.Button("Retry billing", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: c.refreshBilling})
					}
					policy := c.billing.Get()
					if policy == nil {
						if !c.billingBusy.Get() {
							iui.Button("Load billing usage", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: c.refreshBilling})
						}
						return
					}
					if policy.Blacklisted {
						iui.Note(iui.ToneWarning, "This account is blacklisted from PersonalityCore usage.")
					}
					ui.Text("Usage").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
					usageRow("Hourly golds", policy.HourlyGolds)
					usageRow("Hourly bits", policy.HourlyBits)
					usageRow("Daily golds", policy.DailyGolds)
					usageRow("Daily bits", policy.DailyBits)
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("Settling converts unsettled usage into the next billing window.").Style(s.FontSize(11.5), s.TextColor(iui.Dim), s.Grow(1), s.MinWidth(160))
						iui.Button("Settle now", iui.ButtonOptions{
							Kind: iui.KindNeutral, Disabled: c.billingSettleBusy.Get(),
							OnClick: c.settleBilling,
						})
					})
				})
			})
		})
	})
}

func formatUsageNumber(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%.2f", v)
}

func usageLabel(u billingUsage) string {
	if u.Max == nil {
		return formatUsageNumber(u.Used)
	}
	return formatUsageNumber(u.Used) + " / " + formatUsageNumber(*u.Max)
}

func usageProgress(u billingUsage) float64 {
	if u.Max == nil || *u.Max <= 0 {
		return 0
	}
	p := u.Used / *u.Max
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

func usageRow(label string, u billingUsage) {
	progress := usageProgress(u)
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
		s.Radius(iui.RadiusControl), s.Background(iui.Base100),
	))
	row.Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(iui.BaseContent), s.Grow(1))
		ui.Text(usageLabel(u)).Style(s.FontSize(12), s.TextColor(iui.Dim), s.NoShrink(true))
		ring := iui.ProgressRing(iui.ProgressRingOptions{
			Size: 28, Stroke: 3, Label: label + " usage",
			Value: func() float32 { return float32(progress) },
		})
		_ = ring
		percent := "—"
		if u.Max != nil {
			percent = fmt.Sprintf("%.0f%%", progress*100)
		}
		ui.Text(percent).Style(s.FontSize(11), s.TextColor(iui.Faint), s.NoShrink(true))
	})
}

// cloudAccountDialog shows the signed-in Solarpass account details.
func (a *App) cloudAccountDialog() {
	c := a.cloud
	if c == nil {
		return
	}
	appDialog(c.accountDialogOpen, iui.DialogOptions{
		Title: "Solarpass account", MaxWidth: 480,
		OnClose: func() { c.accountDialogOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			user := c.user.Get()
			workspaces := c.workspaces.Get()
			selected := c.workspaceID.Get()
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				row := ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
					iui.UserAvatar(user.Name, nil, iui.AvatarOptions{Size: iui.AvatarLg})
					col := ui.Column().Style(s.Grow(1), s.MinWidth(140), s.Gap(2))
					col.Children(func() {
						name := user.Name
						if name == "" {
							name = "Solarpass account"
						}
						ui.Text(name).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
						handle := user.Handle
						if handle != "" {
							ui.Text(handle).Style(s.FontSize(12), s.TextColor(iui.Dim))
						}
					})
				})
				_ = row
				ui.Text("Workspaces").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(iui.Dim))
				if len(workspaces) == 0 {
					ui.Text("No workspaces on this account.").Style(s.FontSize(12), s.TextColor(iui.Faint))
				}
				for _, ws := range workspaces {
					ws := ws
					name := ws.Name
					if name == "" {
						name = ws.Slug
					}
					line := name + " (" + ws.ID + ")"
					if ws.ID == selected {
						line += " · current"
					}
					ui.Text(line).Style(s.FontSize(12), s.TextColor(iui.BaseContent))
				}
				if user.AvatarURL != "" {
					ui.Text(user.AvatarURL).Style(iui.MonoStyle, s.FontSize(10.5), s.TextColor(iui.Faint), s.Wrap(true))
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
					iui.Button("Close", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.accountDialogOpen.Set(false) }})
					iui.Button("Sign out", iui.ButtonOptions{Kind: iui.KindDanger, OnClick: func() {
						c.accountDialogOpen.Set(false)
						c.signOut()
					}})
				})
			})
		})
	})
}
