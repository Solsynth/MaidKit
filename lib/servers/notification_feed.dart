import 'package:easy_localization/easy_localization.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

import 'maidcafe_metoer.dart';
import 'maidcafe_service.dart';
import 'server_providers.dart';

/// Re-reads the feed and the unread badge together: they are two views of one
/// list, and every mutation (open, refresh, mark all read) changes both.
void refreshMaidCafeNotificationFeeds(WidgetRef ref) {
  ref.invalidate(maidCafeMetoerNotificationsProvider);
  ref.invalidate(maidCafeMetoerUnreadCountProvider);
}

/// The message a failed fetch shows, unwrapped from the transport exception
/// that carries it.
String maidCafeNotificationErrorMessage(Object error) => switch (error) {
  MaidCafeException(:final message) => message,
  MaidCafeMetoerException(:final message) => message,
  _ => error.toString(),
};

/// The signed-in account's MaidCafe notification feed.
///
/// Rendered inside the account panel, which owns the header's mark-all-read
/// and refresh actions; this widget owns the loading, empty, error and list
/// states so the feed itself is reusable.
class NotificationFeed extends ConsumerWidget {
  const NotificationFeed({super.key, required this.onOpen});

  final ValueChanged<MaidCafeMetoerNotification> onOpen;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final list = ref.watch(maidCafeMetoerNotificationsProvider);

    return list.when(
      loading: () => const Padding(
        padding: EdgeInsets.symmetric(vertical: 28),
        child: Center(
          child: SizedBox(
            width: 20,
            height: 20,
            child: CircularProgressIndicator(strokeWidth: 2),
          ),
        ),
      ),
      error: (error, _) => Padding(
        padding: const EdgeInsets.fromLTRB(20, 16, 20, 18),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              Symbols.error,
              size: 26,
              color: scheme.error.withValues(alpha: 0.7),
            ),
            const SizedBox(height: 8),
            Text(
              maidCafeNotificationErrorMessage(error),
              textAlign: TextAlign.center,
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: 4),
            TextButton(
              onPressed: () => refreshMaidCafeNotificationFeeds(ref),
              child: Text('maidCafeRetry'.tr()),
            ),
          ],
        ),
      ),
      data: (items) => items.isEmpty
          ? Padding(
              padding: const EdgeInsets.fromLTRB(20, 20, 20, 24),
              child: Center(
                child: Text(
                  'maidCafeNoNotifications'.tr(),
                  textAlign: TextAlign.center,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ),
            )
          : Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                for (final notification in items)
                  NotificationTile(
                    key: ValueKey(notification.id),
                    notification: notification,
                    onTap: () => onOpen(notification),
                  ),
              ],
            ),
    );
  }
}

/// One row of the feed. An unread row carries its dot and a stronger title so
/// the panel reads as an inbox after the server has been marked read.
class NotificationTile extends StatelessWidget {
  const NotificationTile({
    super.key,
    required this.notification,
    required this.onTap,
  });

  final MaidCafeMetoerNotification notification;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final colors = theme.colorScheme;
    final unread = notification.unread;
    final title = notification.title?.trim() ?? '';
    final createdAt = notification.createdAt.toLocal();

    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(14, 10, 14, 10),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Container(
              width: 34,
              height: 34,
              decoration: BoxDecoration(
                color: unread
                    ? colors.primaryContainer
                    : colors.surfaceContainerHighest,
                borderRadius: BorderRadius.circular(MaidKitRadius.md),
              ),
              child: Icon(
                _notificationIcon(notification.topic),
                size: 19,
                color: unread
                    ? colors.onPrimaryContainer
                    : colors.onSurfaceVariant,
              ),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Expanded(
                        child: Text(
                          title.isNotEmpty
                              ? title
                              : _humanizeTopic(notification.topic),
                          maxLines: 2,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.titleSmall?.copyWith(
                            fontWeight: unread ? FontWeight.w600 : null,
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      Tooltip(
                        message: DateFormat('yyyy-MM-dd HH:mm')
                            .format(createdAt),
                        child: Text(
                          _relativeTime(createdAt),
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: colors.onSurfaceVariant,
                            fontFeatures: const [FontFeature.tabularFigures()],
                          ),
                        ),
                      ),
                    ],
                  ),
                  // The title already is the topic when the cloud sent none, so
                  // the label only repeats it for notifications that have one.
                  if (title.isNotEmpty) ...[
                    const SizedBox(height: 3),
                    Text(
                      _humanizeTopic(notification.topic),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.labelSmall?.copyWith(
                        color: colors.onSurfaceVariant,
                      ),
                    ),
                  ],
                  if (notification.subtitle.trim().isNotEmpty) ...[
                    const SizedBox(height: 4),
                    Text(
                      notification.subtitle.trim(),
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodySmall?.copyWith(
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ],
                  if (notification.body.trim().isNotEmpty) ...[
                    const SizedBox(height: 3),
                    Text(
                      notification.body.trim(),
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: colors.onSurfaceVariant,
                      ),
                    ),
                  ],
                ],
              ),
            ),
            if (unread) ...[
              const SizedBox(width: 8),
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Container(
                  width: 8,
                  height: 8,
                  decoration: BoxDecoration(
                    color: colors.primary,
                    shape: BoxShape.circle,
                  ),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

/// Icon for a notification kind, keyed off the topics the cloud publishes
/// (daemon.alarm.*, daemon.disconnected, webhook.*, user.request, ...).
IconData _notificationIcon(String kind) {
  final topic = kind.toLowerCase();
  if (topic.contains('alarm')) return Symbols.notification_important;
  if (topic.contains('disconnect')) return Symbols.cloud_off;
  if (topic.contains('reconnect')) return Symbols.cloud_done;
  if (topic.contains('fail') || topic.contains('error')) return Symbols.error;
  if (topic.contains('success') || topic.contains('completed')) {
    return Symbols.check_circle;
  }
  if (topic.contains('request')) return Symbols.person_alert;
  if (topic.contains('test')) return Symbols.science;
  if (topic.contains('container')) return Symbols.deployed_code;
  if (topic.contains('job') || topic.contains('cron')) return Symbols.schedule;
  if (topic.contains('webhook')) return Symbols.webhook;
  return Symbols.notifications;
}

/// Falls back to the cloud's own topic spelling when the cloud sent no title:
/// daemon.alarm.disk_used_percent becomes Daemon Alarm Disk Used Percent.
String _humanizeTopic(String topic) {
  final words = topic
      .split(RegExp(r'[._-]+'))
      .where((word) => word.isNotEmpty)
      .toList(growable: false);
  if (words.isEmpty) return 'maidCafeNotifications'.tr();
  return words
      .map((word) => word[0].toUpperCase() + word.substring(1))
      .join(' ');
}

/// Compact age label. Reuses the agent feed's strings so wording stays
/// consistent app-wide; rows older than a week fall back to a date.
String _relativeTime(DateTime time) {
  final local = time.toLocal();
  final difference = DateTime.now().difference(local);
  if (difference.inMinutes < 1) return 'agentJustNow'.tr();
  if (difference.inHours < 1) {
    return 'agentMinutesAgo'.tr(args: ['${difference.inMinutes}']);
  }
  if (difference.inDays < 1) {
    return 'agentHoursAgo'.tr(args: ['${difference.inHours}']);
  }
  if (difference.inDays < 7) {
    return 'agentDaysAgo'.tr(args: ['${difference.inDays}']);
  }
  return DateFormat('yyyy-MM-dd').format(local);
}
