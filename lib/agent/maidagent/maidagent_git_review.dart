import 'package:easy_localization/easy_localization.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

import 'maidagent_controller.dart';
import 'maidagent_diff_panel.dart';
import 'maidagent_providers.dart';
import 'maidagent_ui.dart';

/// The standalone git review tab for one MaidAgent conversation.
///
/// The conversation tab stays a quiet chat; its changes live here so the user
/// can open the diff beside the agent while it works, without burying the
/// session's timeline under a pane switcher.
class MaidAgentGitReviewView extends ConsumerStatefulWidget {
  const MaidAgentGitReviewView({super.key, required this.sessionId});

  final String sessionId;

  @override
  ConsumerState<MaidAgentGitReviewView> createState() =>
      _MaidAgentGitReviewViewState();
}

class _MaidAgentGitReviewViewState
    extends ConsumerState<MaidAgentGitReviewView> {
  var _refreshKey = 0;
  var _loadRequested = false;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final session = ref
        .watch(maidAgentWorkspaceProvider)
        .sessionById(widget.sessionId);

    if (session == null) {
      if (!_loadRequested) {
        _loadRequested = true;
        Future<void>.microtask(() async {
          await ref
              .read(maidAgentWorkspaceProvider.notifier)
              .loadSession(widget.sessionId);
        });
      }
      return MaidKitEmptyState(
        compact: true,
        icon: Symbols.difference,
        title: 'agentHostGitReview'.tr(),
        description: 'agentHostGitReviewMissing'.tr(),
      );
    }

    return Padding(
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.lg,
        MaidKitSpace.sm,
        MaidKitSpace.lg,
        MaidKitSpace.sm,
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Icon(
                maidAgentIcon(session.kind),
                size: 18,
                color: scheme.primary,
              ),
              const SizedBox(width: MaidKitSpace.sm),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'agentHostGitReview'.tr(),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.titleSmall?.copyWith(
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    Text(
                      session.title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
              if (session.cwd?.isNotEmpty == true)
                Text(
                  maidAgentShortPath(session.cwd!),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                    fontFamily: MaidKitFonts.mono,
                  ),
                ),
              const SizedBox(width: MaidKitSpace.sm),
              MaidAgentStatusBadge(status: session.status),
              const SizedBox(width: MaidKitSpace.xs),
              IconButton(
                tooltip: 'agentHostRefresh'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: () => setState(() => _refreshKey++),
                icon: const Icon(Symbols.refresh, size: 18),
              ),
            ],
          ),
          const SizedBox(height: MaidKitSpace.sm),
          Expanded(
            child: MaidAgentDiffPanel(
              key: ValueKey('git-review:${session.id}:$_refreshKey'),
              session: session,
              service: ref.read(maidAgentServiceProvider),
            ),
          ),
        ],
      ),
    );
  }
}
