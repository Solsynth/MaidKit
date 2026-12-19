import 'package:easy_localization/easy_localization.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher_string.dart';

import 'package:maid_kit/shared/presentation/maidkit_alert.dart';
import 'package:maid_kit/shared/presentation/top_bar_popover.dart';
import 'package:maid_kit/theme.dart';

import 'cloud_sync_service.dart';
import 'maidcafe_metoer.dart';
import 'notification_feed.dart';
import 'server_providers.dart';
import 'terminal_tabs_provider.dart';

/// The workspace's account button: the signed-in Solarpass identity with its
/// notification badge, opening the account and inbox panel.
///
/// The avatar is the "who is signed in" readout and the feed's unread count
/// rides on it, because the identity and its notifications are one region of
/// the strip. The panel's header opens the MaidCafe cloud console; with no
/// account linked the button keeps its slot, drops the picture for a neutral
/// icon, and the panel header becomes the sign-in entry.
class CloudAccountButton extends ConsumerWidget {
  const CloudAccountButton({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final scheme = Theme.of(context).colorScheme;
    final user = ref.watch(cloudUserProvider).value;
    final unread = ref.watch(maidCafeMetoerUnreadCountProvider).value ?? 0;
    final label = unread > 99 ? '99+' : '$unread';

    return TopBarPopover(
      menu: TopBarMenu.account,
      buttonBuilder: (context, open, toggle) => IconButton(
        tooltip: user == null
            ? 'settingsCloudSignIn'.tr()
            : 'settingsCloudSignedInAs'.tr(args: [accountLabel(user)]),
        visualDensity: VisualDensity.compact,
        padding: EdgeInsets.zero,
        constraints: const BoxConstraints(minWidth: 40, minHeight: 40),
        onPressed: toggle,
        icon: Badge(
          isLabelVisible: unread > 0,
          label: Text(label),
          child: _CloudAvatar(
            user: user,
            radius: 12,
            backgroundColor: scheme.primaryContainer,
          ),
        ),
      ),
      panelBuilder: (context, close) => AccountMenuPanel(onClose: close),
    );
  }
}

/// The merged identity and notification panel.
///
/// Top row: who is signed in, opening the cloud console. Below: the MaidCafe
/// notification feed with its unread count, mark-all-read and refresh
/// controls. The panel refreshes the feed when it opens, the same way the
/// standalone feed did, because reading the list marks it viewed server-side.
class AccountMenuPanel extends ConsumerStatefulWidget {
  const AccountMenuPanel({super.key, required this.onClose});

  final VoidCallback onClose;

  @override
  ConsumerState<AccountMenuPanel> createState() => _AccountMenuPanelState();
}

class _AccountMenuPanelState extends ConsumerState<AccountMenuPanel> {
  bool _markingAll = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) refreshMaidCafeNotificationFeeds(ref);
    });
  }

  Future<void> _markAllRead() async {
    setState(() => _markingAll = true);
    try {
      await ref.read(maidCafeMetoerClientProvider).markAllRead();
      refreshMaidCafeNotificationFeeds(ref);
    } catch (error) {
      if (mounted) showMaidKitErrorAlert(error);
    } finally {
      if (mounted) setState(() => _markingAll = false);
    }
  }

  Future<void> _openNotification(
    MaidCafeMetoerNotification notification,
  ) async {
    final uri = notification.meta['action_uri']?.toString() ?? '';
    if (!uri.startsWith('http://') && !uri.startsWith('https://')) return;
    await launchUrlString(uri);
    if (!mounted) return;
    refreshMaidCafeNotificationFeeds(ref);
    widget.onClose();
  }

  void _openCloud() {
    widget.onClose();
    ref.read(terminalTabsProvider.notifier).openMaidCafeCloud();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final user = ref.watch(cloudUserProvider).value;
    final unread = ref.watch(maidCafeMetoerUnreadCountProvider).value ?? 0;
    final unreadLabel = unread > 99 ? '99+' : '$unread';
    final reduceMotion = MediaQuery.disableAnimationsOf(context);

    return AnimatedSize(
      duration: reduceMotion
          ? Duration.zero
          : const Duration(milliseconds: 200),
      curve: Curves.easeOutCubic,
      alignment: Alignment.topCenter,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Tooltip(
            message: 'maidCafeCloudTitle'.tr(),
            waitDuration: const Duration(milliseconds: 600),
            child: InkWell(
              onTap: _openCloud,
              child: Padding(
                padding: const EdgeInsets.fromLTRB(14, 12, 10, 12),
                child: Row(
                  children: [
                    _CloudAvatar(
                      user: user,
                      radius: 16,
                      backgroundColor: scheme.primaryContainer,
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            user == null
                                ? 'settingsCloudSignIn'.tr()
                                : user.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.titleSmall?.copyWith(
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          const SizedBox(height: 1),
                          Text(
                            user != null && user.handle.trim().isNotEmpty
                                ? user.handle.trim()
                                : 'maidCafeCloudTitle'.tr(),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(width: 8),
                    Icon(
                      Symbols.chevron_right,
                      size: 18,
                      color: scheme.onSurfaceVariant,
                    ),
                  ],
                ),
              ),
            ),
          ),
          Divider(
            height: 1,
            thickness: 1,
            color: scheme.outlineVariant.withValues(alpha: 0.5),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(14, 8, 6, 2),
            child: Row(
              children: [
                Text(
                  'maidCafeNotifications'.tr(),
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontWeight: FontWeight.w600,
                  ),
                ),
                if (unread > 0) ...[
                  const SizedBox(width: 8),
                  Text(
                    'accountMenuUnread'.tr(args: [unreadLabel]),
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: scheme.primary,
                      fontWeight: FontWeight.w600,
                      fontFamily: MaidKitFonts.mono,
                      fontFeatures: const [FontFeature.tabularFigures()],
                    ),
                  ),
                ],
                const Spacer(),
                IconButton(
                  tooltip: 'maidCafeMarkAllRead'.tr(),
                  visualDensity: VisualDensity.compact,
                  padding: EdgeInsets.zero,
                  constraints: const BoxConstraints.tightFor(
                    width: 32,
                    height: 32,
                  ),
                  onPressed: _markingAll ? null : _markAllRead,
                  icon: _markingAll
                      ? SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(
                            strokeWidth: 2,
                            color: scheme.primary,
                          ),
                        )
                      : const Icon(Symbols.done_all, size: 18),
                ),
                IconButton(
                  tooltip: 'maidCafeRefresh'.tr(),
                  visualDensity: VisualDensity.compact,
                  padding: EdgeInsets.zero,
                  constraints: const BoxConstraints.tightFor(
                    width: 32,
                    height: 32,
                  ),
                  onPressed: () => refreshMaidCafeNotificationFeeds(ref),
                  icon: const Icon(Symbols.refresh, size: 18),
                ),
              ],
            ),
          ),
          if (_markingAll)
            LinearProgressIndicator(minHeight: 2, color: scheme.primary),
          Flexible(
            child: SingleChildScrollView(
              padding: const EdgeInsets.only(bottom: 8),
              child: NotificationFeed(
                onOpen: (notification) => _openNotification(notification),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _CloudAvatar extends StatelessWidget {
  const _CloudAvatar({
    required this.user,
    required this.radius,
    required this.backgroundColor,
  });

  final CloudUser? user;
  final double radius;
  final Color backgroundColor;

  @override
  Widget build(BuildContext context) {
    final user = this.user;
    if (user == null) {
      return Icon(Symbols.account_circle, size: radius * 2);
    }
    final avatarUrl = user.avatarUrl;
    final theme = Theme.of(context);
    return CircleAvatar(
      radius: radius,
      backgroundColor: backgroundColor,
      // Decode to button size, not the source image's resolution.
      foregroundImage: avatarUrl == null
          ? null
          : ResizeImage(NetworkImage(avatarUrl), width: 96),
      child: Text(
        user.initials,
        style: theme.textTheme.labelMedium?.copyWith(
          color: theme.colorScheme.onPrimaryContainer,
        ),
      ),
    );
  }
}

/// The display name with the Solar handle beside it when the account has one,
/// so two accounts sharing a display name still read as different people.
String accountLabel(CloudUser user) {
  final handle = user.handle.trim();
  return handle.isEmpty ? user.name : '${user.name} ($handle)';
}
