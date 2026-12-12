import 'dart:convert';

import 'package:easy_localization/easy_localization.dart';
import 'package:file_picker/file_picker.dart';
import 'package:dartssh2/dartssh2.dart' show SSHKeyPair;
import 'package:flutter/services.dart' show Clipboard, ClipboardData;
import 'package:material_ui/material_ui.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:material_symbols_icons/symbols.dart';

import 'package:maid_kit/data/local/app_database.dart';

import 'credential_generator.dart';
import 'server_models.dart';
import 'server_providers.dart';
import 'ssh_agent_client.dart';
import 'ssh_agent_key_picker.dart';
import 'ssh_key_generator_dialog.dart';

/// Opens the credential editor sheet; returns the draft when saved.
Future<SavedCredentialDraft?> showCredentialEditorSheet(
  BuildContext context, {
  SavedCredentialDraft? initial,
}) => showModalBottomSheet<SavedCredentialDraft>(
  context: context,
  isScrollControlled: true,
  useSafeArea: true,
  builder: (_) => _CredentialEditorSheet(initial: initial),
);

class CredentialsPage extends ConsumerWidget {
  const CredentialsPage({super.key, this.showHeader = true});

  final bool showHeader;
  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final credentials = ref.watch(savedCredentialsProvider);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (showHeader)
          LayoutBuilder(
            builder: (context, constraints) {
              final header = Text(
                'assetsCredentialsTitle'.tr(),
                style: Theme.of(context).textTheme.titleLarge,
              );
              final addButton = FilledButton.icon(
                onPressed: () => _addCredential(context, ref),
                icon: const Icon(Symbols.add),
                label: Text('settingsCredentialAdd'.tr()),
              );
              return constraints.maxWidth < 600
                  ? Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [header, const SizedBox(height: 8), addButton],
                    )
                  : Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [header, addButton],
                    );
            },
          ),
        Text(
          'assetsCredentialsDescription'.tr(),
          style: Theme.of(context).textTheme.bodyMedium,
        ),
        const SizedBox(height: 12),
        credentials.when(
          loading: () => const LinearProgressIndicator(),
          error: (error, _) => Text(error.toString()),
          data: (items) => Column(
            children: [
              for (final credential in items)
                ListTile(
                  contentPadding: const EdgeInsets.symmetric(horizontal: 8),
                  leading: Icon(switch (_typeOf(credential)) {
                    CredentialType.privateKey ||
                    CredentialType.sshAgent => Symbols.key,
                    _ => Symbols.password,
                  }),
                  title: Text(credential.name),
                  subtitle: Text(switch (_typeOf(credential)) {
                    CredentialType.privateKey => 'serverAuthPrivateKey'.tr(),
                    CredentialType.sshAgent => 'serverAuthSshAgent'.tr(),
                    _ => 'serverAuthPassword'.tr(),
                  }),
                  trailing: Wrap(
                    spacing: 4,
                    children: [
                      IconButton(
                        tooltip: 'settingsCredentialEdit'.tr(),
                        onPressed: () =>
                            _editCredential(context, ref, credential),
                        icon: const Icon(Symbols.edit),
                      ),
                      IconButton(
                        tooltip: 'commonDelete'.tr(),
                        onPressed: () =>
                            _deleteCredential(context, ref, credential),
                        icon: const Icon(Symbols.delete_outline),
                      ),
                    ],
                  ),
                ),
            ],
          ),
        ),
      ],
    );
  }

  Future<void> _addCredential(BuildContext context, WidgetRef ref) async {
    final draft = await showCredentialEditorSheet(context);
    if (draft == null) return;
    try {
      await ref.read(serverRepositoryProvider).createCredential(draft);
    } catch (error) {
      if (context.mounted) _showMessage(context, error.toString());
    }
  }

  Future<void> _editCredential(
    BuildContext context,
    WidgetRef ref,
    SavedCredential credential,
  ) async {
    try {
      final value = await ref
          .read(serverRepositoryProvider)
          .decryptCredential(credential);
      if (!context.mounted) return;
      final draft = await showCredentialEditorSheet(
        context,
        initial: SavedCredentialDraft(name: credential.name, credential: value),
      );
      if (draft != null) {
        await ref
            .read(serverRepositoryProvider)
            .updateCredential(credential, draft);
      }
    } catch (error) {
      if (context.mounted) _showMessage(context, error.toString());
    }
  }

  Future<void> _deleteCredential(
    BuildContext context,
    WidgetRef ref,
    SavedCredential credential,
  ) async {
    final repository = ref.read(serverRepositoryProvider);
    final uses = await repository.serversUsingCredential(credential.id);
    if (!context.mounted) return;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('settingsCredentialDeleteTitle').tr(),
        content: Text(
          'settingsCredentialDeleteDescription'.tr(args: ['$uses']),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('commonCancel').tr(),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('commonDelete').tr(),
          ),
        ],
      ),
    );
    if (confirmed == true) await repository.deleteCredential(credential);
  }
}

CredentialType? _typeOf(SavedCredential credential) =>
    CredentialType.values.asNameMap()[credential.credentialType];

class _CredentialEditorSheet extends StatefulWidget {
  const _CredentialEditorSheet({this.initial});

  final SavedCredentialDraft? initial;

  @override
  State<_CredentialEditorSheet> createState() => _CredentialEditorSheetState();
}

class _CredentialEditorSheetState extends State<_CredentialEditorSheet> {
  final _form = GlobalKey<FormState>();
  final _name = TextEditingController();
  final _secret = TextEditingController();
  final _passphrase = TextEditingController();
  CredentialType _type = CredentialType.privateKey;
  SshAgentIdentity? _agentKey;
  bool _revealSecret = false;

  @override
  void initState() {
    super.initState();
    final initial = widget.initial;
    if (initial == null) return;
    _name.text = initial.name;
    _type = initial.credential.type;
    _secret.text =
        initial.credential.password ?? initial.credential.privateKey ?? '';
    _passphrase.text = initial.credential.keyPassphrase ?? '';
    final agentKey = initial.credential.agentPublicKey;
    if (initial.credential.type == CredentialType.sshAgent &&
        agentKey != null &&
        agentKey.isNotEmpty) {
      try {
        _agentKey = SshAgentIdentity(
          publicKey: base64Decode(agentKey),
          comment: initial.credential.agentComment ?? '',
        );
      } on FormatException {
        _agentKey = null;
      }
    }
  }

  @override
  void dispose() {
    _name.dispose();
    _secret.dispose();
    _passphrase.dispose();
    super.dispose();
  }

  String? _required(String? value) =>
      value == null || value.trim().isEmpty ? 'commonRequired'.tr() : null;
  String? _requiredSecret(String? value) =>
      value == null || value.isEmpty ? 'commonRequired'.tr() : null;

  Future<void> _pickKey() async {
    final file = await FilePicker.pickFile();
    if (file == null) return;
    final bytes = await file.readAsBytes();
    if (mounted) setState(() => _secret.text = String.fromCharCodes(bytes));
  }

  void _generatePassword() {
    setState(() {
      _secret.text = generatePassword();
      // A generated password nobody can read is useless: show it, so it can be
      // written straight to the server.
      _revealSecret = true;
    });
    showSnackBar('credentialsPasswordGenerated'.tr());
  }

  Future<void> _chooseAgentKey() async {
    final key = await showSshAgentKeyPicker(context);
    if (key == null || !mounted) return;
    setState(() => _agentKey = key);
  }

  Future<void> _copySecret() async {
    if (_secret.text.isEmpty) return;
    await Clipboard.setData(ClipboardData(text: _secret.text));
    if (!mounted) return;
    showSnackBar('commonCopiedToClipboard'.tr());
  }

  /// Fills the form with a key pair the user generated in the dialog: the
  /// private key becomes the secret, the passphrase that protects it stays in
  /// the field, and the public key goes to the clipboard for
  /// `authorized_keys`.
  Future<void> _generateKey() async {
    final result = await showSshKeyGeneratorDialog(
      context,
      initialPassphrase: _passphrase.text,
    );
    if (result == null || !mounted) return;
    setState(() {
      _type = CredentialType.privateKey;
      _secret.text = result.pair.privateKeyPem;
      _passphrase.text = result.passphrase;
      if (_name.text.trim().isEmpty) _name.text = result.pair.comment;
    });
    await Clipboard.setData(ClipboardData(text: result.pair.publicKey));
    if (!mounted) return;
    showSnackBar('credentialsKeyPublicCopied'.tr());
  }

  void _save() {
    if (!_form.currentState!.validate()) return;
    final credential = switch (_type) {
      CredentialType.password => ServerCredential.password(_secret.text),
      CredentialType.privateKey => ServerCredential.privateKey(
        privateKey: _secret.text,
        keyPassphrase: _passphrase.text.isEmpty ? null : _passphrase.text,
      ),
      CredentialType.sshAgent => ServerCredential.sshAgent(
        agentPublicKey: base64Encode(_agentKey!.publicKey),
        agentComment: _agentKey!.comment.isEmpty ? null : _agentKey!.comment,
      ),
      CredentialType.none => const ServerCredential.none(),
    };
    // A passphrase-protected PEM without its passphrase is unusable: the
    // connection would fail to parse the key, not ask for the passphrase.
    if (credential.type == CredentialType.privateKey &&
        credential.keyPassphrase == null &&
        _encryptedPem(credential.privateKey!)) {
      _showMessage(context, 'credentialsKeyPassphraseRequired'.tr());
      return;
    }
    Navigator.pop(
      context,
      SavedCredentialDraft(name: _name.text, credential: credential),
    );
  }

  /// Whether [pem] carries a passphrase-protected private key. Unparseable text
  /// is left to the connection manager to reject.
  static bool _encryptedPem(String pem) {
    try {
      return SSHKeyPair.isEncryptedPem(pem);
    } catch (_) {
      return false;
    }
  }

  @override
  Widget build(BuildContext context) => SizedBox(
    width: 560,
    child: SheetScaffold(
      titleText: widget.initial == null
          ? 'settingsCredentialAdd'.tr()
          : 'settingsCredentialEdit'.tr(),
      heightFactor: 0.62,
      child: Form(
        key: _form,
        child: ListView(
          padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
          children: [
            TextFormField(
              controller: _name,
              autofocus: true,
              decoration: InputDecoration(
                labelText: 'settingsCredentialName'.tr(),
              ),
              validator: _required,
            ),
            const SizedBox(height: 12),
            SegmentedButton<CredentialType>(
              segments: [
                ButtonSegment(
                  value: CredentialType.password,
                  label: Text('serverAuthPassword'.tr()),
                ),
                ButtonSegment(
                  value: CredentialType.privateKey,
                  label: Text('serverAuthPrivateKey'.tr()),
                ),
                ButtonSegment(
                  value: CredentialType.sshAgent,
                  label: Text('serverAuthSshAgent'.tr()),
                  enabled: SshAgentClient.isSupported,
                  tooltip: SshAgentClient.isSupported
                      ? null
                      : 'serverAgentUnavailable'.tr(),
                ),
              ],
              selected: {_type},
              onSelectionChanged: (value) =>
                  setState(() => _type = value.first),
            ),
            const SizedBox(height: 12),
            if (_type == CredentialType.password) ...[
              TextFormField(
                controller: _secret,
                obscureText: !_revealSecret,
                decoration: InputDecoration(
                  labelText: 'serverPasswordLabel'.tr(),
                  suffixIcon: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      IconButton(
                        tooltip:
                            (_revealSecret
                                    ? 'credentialsHidePassword'
                                    : 'credentialsShowPassword')
                                .tr(),
                        onPressed: () =>
                            setState(() => _revealSecret = !_revealSecret),
                        icon: Icon(
                          _revealSecret
                              ? Symbols.visibility_off
                              : Symbols.visibility,
                        ),
                      ),
                      IconButton(
                        tooltip: 'commonCopy'.tr(),
                        onPressed: _copySecret,
                        icon: const Icon(Symbols.content_copy),
                      ),
                    ],
                  ),
                ),
                validator: _requiredSecret,
              ),
              Align(
                alignment: AlignmentDirectional.centerStart,
                child: TextButton.icon(
                  onPressed: _generatePassword,
                  icon: const Icon(Symbols.casino, size: 18),
                  label: Text('credentialsGeneratePassword'.tr()),
                ),
              ),
            ] else if (_type == CredentialType.privateKey) ...[
              TextFormField(
                controller: _secret,
                minLines: 4,
                maxLines: 7,
                decoration: InputDecoration(
                  labelText: 'serverPrivateKeyLabel'.tr(),
                  suffixIcon: IconButton(
                    tooltip: 'credentialsKeyImport'.tr(),
                    onPressed: _pickKey,
                    icon: const Icon(Symbols.upload_file),
                  ),
                ),
                validator: _required,
              ),
              Align(
                alignment: AlignmentDirectional.centerStart,
                child: TextButton.icon(
                  onPressed: _generateKey,
                  icon: const Icon(Symbols.key, size: 18),
                  label: Text('credentialsGenerateKey'.tr()),
                ),
              ),
              const SizedBox(height: 12),
              TextFormField(
                controller: _passphrase,
                obscureText: true,
                decoration: InputDecoration(
                  labelText: 'serverKeyPassphraseLabel'.tr(),
                ),
              ),
            ] else ...[
              FormField<SshAgentIdentity?>(
                initialValue: _agentKey,
                validator: (_) =>
                    _agentKey == null ? 'commonRequired'.tr() : null,
                builder: (field) => Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    InputDecorator(
                      decoration: InputDecoration(
                        labelText: 'serverAgentKeyLabel'.tr(),
                        errorText: field.errorText,
                        helperText: 'serverAgentKeyHint'.tr(),
                        helperMaxLines: 3,
                      ),
                      child: Text(_agentKey?.label ?? 'serverAgentNoKey'.tr()),
                    ),
                    if (_agentKey != null)
                      Padding(
                        padding: const EdgeInsets.only(top: 4),
                        child: Text(
                          _agentKey!.fingerprint,
                          style: Theme.of(context).textTheme.bodySmall
                              ?.copyWith(
                                fontFamily: 'IBM Plex Mono',
                                color: Theme.of(
                                  context,
                                ).colorScheme.onSurfaceVariant,
                              ),
                        ),
                      ),
                    Align(
                      alignment: AlignmentDirectional.centerStart,
                      child: TextButton.icon(
                        onPressed: _chooseAgentKey,
                        icon: const Icon(Symbols.key, size: 18),
                        label: Text('serverAgentChooseKey'.tr()),
                      ),
                    ),
                  ],
                ),
              ),
            ],
            const SizedBox(height: 24),
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                TextButton(
                  onPressed: () => Navigator.pop(context),
                  child: Text('commonCancel'.tr()),
                ),
                const SizedBox(width: 8),
                FilledButton(onPressed: _save, child: Text('commonSave'.tr())),
              ],
            ),
          ],
        ),
      ),
    ),
  );
}

void _showMessage(BuildContext context, String message) {
  showSnackBar(message);
}
