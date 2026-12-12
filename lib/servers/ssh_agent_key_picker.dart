import 'package:easy_localization/easy_localization.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'ssh_agent_client.dart';

/// Lists the keys the local SSH agent currently holds and returns the picked
/// one, or null when the user cancels.
Future<SshAgentIdentity?> showSshAgentKeyPicker(BuildContext context) {
  if (!SshAgentClient.isSupported) return Future<SshAgentIdentity?>.value();
  return showDialog<SshAgentIdentity>(
    context: context,
    builder: (_) => const _SshAgentKeyPickerDialog(),
  );
}

class _SshAgentKeyPickerDialog extends StatefulWidget {
  const _SshAgentKeyPickerDialog();

  @override
  State<_SshAgentKeyPickerDialog> createState() =>
      _SshAgentKeyPickerDialogState();
}

class _SshAgentKeyPickerDialogState extends State<_SshAgentKeyPickerDialog> {
  late Future<List<SshAgentIdentity>> _identities = _load();

  Future<List<SshAgentIdentity>> _load() => const SshAgentClient().identities();

  void _reload() => setState(() => _identities = _load());

  @override
  Widget build(BuildContext context) => AlertDialog(
    title: Text('sshAgentPickerTitle'.tr()),
    content: SizedBox(
      width: 480,
      child: FutureBuilder<List<SshAgentIdentity>>(
        future: _identities,
        builder: (context, snapshot) {
          if (snapshot.connectionState != ConnectionState.done) {
            return const SizedBox(
              height: 120,
              child: Center(child: CircularProgressIndicator()),
            );
          }
          if (snapshot.hasError) {
            final error = snapshot.error;
            return Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  error is SshAgentException ? error.message : '$error',
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
                const SizedBox(height: 12),
                TextButton.icon(
                  onPressed: _reload,
                  icon: const Icon(Symbols.refresh, size: 18),
                  label: Text('commonRetry'.tr()),
                ),
              ],
            );
          }
          final identities = snapshot.data ?? const <SshAgentIdentity>[];
          if (identities.isEmpty) {
            return Text('sshAgentNoKeys'.tr());
          }
          return ConstrainedBox(
            constraints: const BoxConstraints(maxHeight: 360),
            child: ListView.builder(
              shrinkWrap: true,
              itemCount: identities.length,
              itemBuilder: (context, index) {
                final identity = identities[index];
                return ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading: const Icon(Symbols.key),
                  title: Text(
                    identity.comment.isEmpty
                        ? identity.algorithm
                        : identity.comment,
                  ),
                  subtitle: Text(
                    '${identity.algorithm}\n${identity.fingerprint}',
                  ),
                  isThreeLine: true,
                  onTap: () => Navigator.of(context).pop(identity),
                );
              },
            ),
          );
        },
      ),
    ),
    actions: [
      TextButton(
        onPressed: () => Navigator.of(context).pop(),
        child: Text('commonCancel'.tr()),
      ),
      TextButton.icon(
        onPressed: _reload,
        icon: const Icon(Symbols.refresh, size: 18),
        label: Text('commonRefresh'.tr()),
      ),
    ],
  );
}
