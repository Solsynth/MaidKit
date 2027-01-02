package app

import (
	"fmt"
	"strings"

	"maidkit/internal/cloud"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func unreadBadgeLabel(count int) string {
	if count <= 0 {
		return ""
	}
	if count > 99 {
		return "99+"
	}
	return fmt.Sprint(count)
}

// notificationBell is the workspace rail bell with the unread badge.
func (a *App) notificationBell() {
	c := a.cloud
	if c == nil {
		return
	}
	p := a.colors
	ui.Dynamic(func() {
		count := c.unread.Get()
		signedIn := c.signedIn.Get()
		label := "Notifications"
		if !signedIn {
			label = "Notifications · sign in to view"
		}
		btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
			s.Width(28), s.Height(26), s.Padding(0), s.NoShrink(true),
			s.Radius(iui.RadiusControl), s.Background(s.Transparent),
			s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.Background(p.ContainerHigh)),
			s.Pressed(s.Background(p.ContainerHighest)),
		))
		btn.OnClick(func() { c.openNotifications() })
		btn.Children(func() {
			box := ui.Box().Style(s.Of(s.Position(s.Relative), s.Width(18), s.Height(18)))
			box.Children(func() {
				iui.NotificationsIcon.Element(18).Style(s.TextColor(p.OnSurfaceVariant))
				if badge := unreadBadgeLabel(count); badge != "" && signedIn {
					badgeBox := ui.Box().Style(s.Of(
						s.Position(s.Absolute), s.Top(-6), s.Right(-8),
						s.MinWidth(14), s.Height(14), s.Padding(0, 3),
						s.Radius(iui.RadiusCapsule), s.Background(iui.Error),
						s.Align(s.Center), s.Justify(s.Center),
					))
					badgeBox.Children(func() {
						ui.Text(badge).Style(s.Of(
							s.Font(iui.FontSans), s.FontSize(9), s.FontWeight(s.Bold),
							s.TextColor(iui.ErrorContent), s.NoWrap(true),
						))
					})
				}
			})
		})
	})
}

func (a *App) notificationsDialog() {
	c := a.cloud
	if c == nil {
		return
	}
	appDialog(c.notifOpen, iui.DialogOptions{
		Title: "Notifications", MaxWidth: 580, MaxHeight: 720,
		OnClose: func() { c.notifOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			if !c.signedIn.Get() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					iui.Note(iui.ToneInfo, "Sign in with Solarpass to receive Metoer notifications and unread counts.")
					ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
						iui.Button("Close", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.notifOpen.Set(false) }})
						iui.ButtonPrimary("Sign in with Solarpass", iui.ButtonOptions{OnClick: func() {
							c.notifOpen.Set(false)
							c.openSignIn()
						}})
					})
				})
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					iui.Button("Refresh notifications", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: c.loadNotifications,
					})
					iui.Button("Mark all read", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: c.markAllNotificationsRead,
					})
				})
				if msg := c.notifError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
					iui.Button("Retry notifications", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: c.loadNotifications,
					})
				}
				if c.notifBusy.Get() && len(c.notifications.Get()) == 0 {
					ui.Text("Loading notifications…").Style(s.FontSize(13), s.TextColor(iui.Dim))
					return
				}
				items := c.notifications.Get()
				if len(items) == 0 {
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.NotificationsIcon,
						Title: "No notifications",
						Body:  "You're all caught up. New Metoer notifications appear here.",
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					for _, item := range items {
						a.notificationRow(item)
					}
				})
			})
		})
	})
}

func (a *App) notificationRow(n cloud.Notification) {
	url := validNotificationActionURL(n.Meta)
	row := ui.ButtonBase().Label(n.Title)
	row.Style(s.Of(
		pageMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Direction(s.Vertical), s.Width(s.Fill), s.Padding(10, 12), s.Gap(4),
		s.Radius(iui.RadiusControl), s.Background(iui.CardBg),
		s.Hover(s.Background(iui.CardBgHover)),
		s.TextColor(iui.BaseContent),
	))
	if url != "" {
		row.OnClick(func() { a.openExternalURL(url) })
	}
	row.Children(func() {
		head := ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true))
		head.Children(func() {
			if n.ViewedAt == nil {
				dot := ui.Box().Style(s.Of(
					s.Width(8), s.Height(8), s.Radius(iui.RadiusCapsule),
					s.Background(iui.Primary), s.NoShrink(true),
				))
				dot.Label("Unread")
			}
			title := n.Title
			if strings.TrimSpace(title) == "" {
				title = "Notification"
			}
			ui.Text(title).Style(s.Of(
				s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
				s.Grow(1), s.MinWidth(0),
			))
			if !n.CreatedAt.IsZero() {
				ui.Text(relativeTime(n.CreatedAt, a.now())).Style(s.FontSize(11), s.TextColor(iui.Faint), s.NoShrink(true))
			}
		})
		if n.Subtitle != "" {
			ui.Text(n.Subtitle).Style(s.FontSize(12), s.TextColor(iui.Dim))
		}
		if n.Content != "" {
			ui.Text(n.Content).Style(s.FontSize(12), s.TextColor(iui.Dim), s.LineHeight(1.5))
		}
		if url != "" {
			ui.Text("Open link").Style(s.FontSize(11), s.TextColor(iui.Primary))
		}
	})
}
