import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:maid_kit/agent/agent_attachment.dart';
import 'package:maid_kit/agent/agent_composer.dart';
import 'package:maid_kit/agent/agent_mention.dart';
import 'package:maid_kit/agent/agent_reasoning.dart';
import 'package:maid_kit/theme.dart';

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    await EasyLocalization.ensureInitialized();
    EasyLocalization.logger.enableBuildModes = [];
  });

  /// Pumps the composer over a harness that owns the attachment list, the way
  /// the chat page does.
  Future<void> pumpComposer(
    WidgetTester tester, {
    required TextEditingController controller,
    List<AgentAttachment> attachments = const [],
    bool working = false,
    bool enabled = true,
    AgentReasoning reasoning = AgentReasoning.modelDefault,
    ValueChanged<AgentReasoning>? onReasoningChanged,
    VoidCallback? onSubmit,
    VoidCallback? onStop,
    List<AgentMention> mentionCandidates = const [],
  }) async {
    await tester.pumpWidget(
      EasyLocalization(
        supportedLocales: const [Locale('en', 'US')],
        path: 'assets/translations',
        fallbackLocale: const Locale('en', 'US'),
        useFallbackTranslations: true,
        child: MaterialApp(
          home: _Harness(
            controller: controller,
            attachments: attachments,
            working: working,
            enabled: enabled,
            reasoning: reasoning,
            onReasoningChanged: onReasoningChanged,
            onSubmit: onSubmit,
            onStop: onStop,
            mentionCandidates: mentionCandidates,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();
  }

  IconButton buttonWith(WidgetTester tester, IconData icon) =>
      tester.widget<IconButton>(
        find
            .ancestor(of: find.byIcon(icon), matching: find.byType(IconButton))
            .first,
      );

  group('send gating', () {
    testWidgets('nothing to send keeps the send button disabled', (
      tester,
    ) async {
      final controller = TextEditingController();
      await pumpComposer(tester, controller: controller);
      expect(buttonWith(tester, Symbols.send).onPressed, isNull);

      controller.text = 'check nginx';
      await tester.pump();
      expect(buttonWith(tester, Symbols.send).onPressed, isNotNull);
    });

    testWidgets('an attachment alone is enough to send', (tester) async {
      final controller = TextEditingController();
      await pumpComposer(
        tester,
        controller: controller,
        attachments: const [AgentAttachment(name: 'app.log', content: 'boom')],
      );
      expect(find.text('app.log'), findsOneWidget);
      expect(buttonWith(tester, Symbols.send).onPressed, isNotNull);
    });

    testWidgets('an attachment that could not be read holds the turn', (
      tester,
    ) async {
      final controller = TextEditingController(text: 'check nginx');
      await pumpComposer(
        tester,
        controller: controller,
        attachments: const [AgentAttachment(name: 'blob.bin', error: 'binary')],
      );
      expect(buttonWith(tester, Symbols.send).onPressed, isNull);
    });

    testWidgets('a pending proposal disables the field and its attach button', (
      tester,
    ) async {
      final controller = TextEditingController(text: 'check nginx');
      await pumpComposer(tester, controller: controller, enabled: false);
      expect(tester.widget<TextField>(find.byType(TextField)).enabled, isFalse);
      expect(buttonWith(tester, Symbols.attach_file).onPressed, isNull);
    });
  });

  testWidgets('removing a queued attachment clears it from the strip', (
    tester,
  ) async {
    final controller = TextEditingController();
    await pumpComposer(
      tester,
      controller: controller,
      attachments: const [AgentAttachment(name: 'app.log', content: 'boom')],
    );
    expect(find.text('app.log'), findsOneWidget);

    await tester.tap(find.byIcon(Symbols.close));
    await tester.pump();
    expect(find.text('app.log'), findsNothing);
    expect(buttonWith(tester, Symbols.send).onPressed, isNull);
  });

  testWidgets('a pasted block leaves the field and becomes an attachment', (
    tester,
  ) async {
    final controller = TextEditingController();
    await pumpComposer(tester, controller: controller);
    await tester.enterText(find.byType(TextField), 'keep this');
    await tester.pump();

    final block = List.generate(200, (index) => 'log line $index').join('\n');
    expect(block.length, greaterThan(kPasteTextAttachmentChars));
    await tester.enterText(find.byType(TextField), 'keep this\n$block');
    await tester.pump();

    // The message stays as it was written; the block is queued beside it.
    expect(controller.text, 'keep this');
    expect(find.byIcon(Symbols.description), findsOneWidget);
    expect(buttonWith(tester, Symbols.send).onPressed, isNotNull);
  });

  testWidgets('a short paste stays in the field', (tester) async {
    final controller = TextEditingController();
    await pumpComposer(tester, controller: controller);
    await tester.enterText(find.byType(TextField), 'a short log line');
    await tester.pump();

    expect(controller.text, 'a short log line');
    expect(find.byIcon(Symbols.description), findsNothing);
  });

  testWidgets('Enter sends and Shift+Enter breaks the line', (tester) async {
    var sends = 0;
    final controller = TextEditingController(text: 'check nginx');
    await pumpComposer(tester, controller: controller, onSubmit: () => sends++);
    controller.selection = TextSelection.collapsed(
      offset: controller.text.length,
    );
    await tester.tap(find.byType(TextField));
    await tester.pump();

    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pump();
    expect(sends, 1);
    expect(controller.text, 'check nginx');

    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pump();
    expect(sends, 1);
    expect(controller.text, 'check nginx\n');
  });

  testWidgets('Enter confirms a Latin IME composition before sending', (
    tester,
  ) async {
    var sends = 0;
    final controller = TextEditingController();
    await pumpComposer(tester, controller: controller, onSubmit: () => sends++);
    await tester.tap(find.byType(TextField));
    tester.testTextInput.updateEditingValue(
      const TextEditingValue(
        text: 'hello',
        selection: TextSelection.collapsed(offset: 5),
        composing: TextRange(start: 0, end: 5),
      ),
    );
    await tester.pump();

    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pump();
    expect(sends, 0);
    expect(controller.text, 'hello');
    // The marked text is still the IME's: nothing confirmed it but the IME.
    expect(controller.value.composing, const TextRange(start: 0, end: 5));

    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pump();
    expect(sends, 0);
    expect(controller.text, 'hello');
    expect(controller.value.composing, const TextRange(start: 0, end: 5));

    tester.testTextInput.updateEditingValue(
      const TextEditingValue(
        text: 'hello',
        selection: TextSelection.collapsed(offset: 5),
      ),
    );
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pump();
    expect(sends, 1);
  });

  testWidgets('a working turn queues instead of sending, and offers stop', (
    tester,
  ) async {
    var submits = 0;
    var stops = 0;
    final controller = TextEditingController(text: 'and then restart it');
    await pumpComposer(
      tester,
      controller: controller,
      working: true,
      onSubmit: () => submits++,
      onStop: () => stops++,
    );

    expect(find.byIcon(Symbols.schedule), findsOneWidget);
    expect(find.byIcon(Symbols.stop), findsOneWidget);

    await tester.tap(find.byIcon(Symbols.schedule));
    await tester.pump();
    expect(submits, 1);

    await tester.tap(find.byIcon(Symbols.stop));
    await tester.pump();
    expect(stops, 1);
  });

  group('resource mentions', () {
    // Two candidates of one kind plus one of another: the menu has to tell
    // apart what typed letters match and what kind each row is.
    const candidates = [
      AgentMention(
        kind: AgentMentionKind.server,
        id: 3,
        name: 'web',
        detail: 'root@10.0.0.3',
      ),
      AgentMention(
        kind: AgentMentionKind.server,
        id: 4,
        name: 'db',
        detail: 'root@10.0.0.4',
      ),
      AgentMention(kind: AgentMentionKind.snippet, id: 7, name: 'backup'),
    ];

    Future<TextEditingController> typeAtSign(WidgetTester tester) async {
      final controller = TextEditingController();
      await pumpComposer(
        tester,
        controller: controller,
        mentionCandidates: candidates,
      );
      await tester.tap(find.byType(TextField));
      await tester.enterText(find.byType(TextField), '@');
      await tester.pump();
      return controller;
    }

    testWidgets('typing @ lists servers, snippets and skills', (tester) async {
      await typeAtSign(tester);
      expect(find.text('web'), findsOneWidget);
      expect(find.text('db'), findsOneWidget);
      expect(find.text('backup'), findsOneWidget);
    });

    testWidgets('the query narrows the list to matching names', (tester) async {
      await typeAtSign(tester);
      await tester.enterText(find.byType(TextField), '@ba');
      await tester.pump();
      expect(find.text('backup'), findsOneWidget);
      expect(find.text('web'), findsNothing);
      expect(find.text('db'), findsNothing);
    });

    testWidgets('Enter takes the lit resource and writes its token', (
      tester,
    ) async {
      final controller = await typeAtSign(tester);
      // `@db` matches one row, so the first row is also the only one.
      await tester.enterText(find.byType(TextField), '@db');
      await tester.pump();
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();

      expect(controller.text, '@db ');
      // The chip on the strip names the resource the menu took.
      expect(find.byIcon(Symbols.dns), findsOneWidget);
      // Enter took the resource instead of sending the message.
      expect(find.byType(TextField), findsOneWidget);
    });

    testWidgets('Enter does not take a resource during composition', (
      tester,
    ) async {
      var sends = 0;
      final controller = TextEditingController();
      await pumpComposer(
        tester,
        controller: controller,
        mentionCandidates: candidates,
        onSubmit: () => sends++,
      );
      await tester.tap(find.byType(TextField));
      tester.testTextInput.updateEditingValue(
        const TextEditingValue(
          text: '@db',
          selection: TextSelection.collapsed(offset: 3),
          composing: TextRange(start: 0, end: 3),
        ),
      );
      await tester.pump();

      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();
      expect(controller.text, '@db');
      expect(sends, 0);

      tester.testTextInput.updateEditingValue(
        const TextEditingValue(
          text: '@db',
          selection: TextSelection.collapsed(offset: 3),
        ),
      );
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();
      expect(controller.text, '@db ');
      expect(sends, 0);
    });

    testWidgets('the menu waits for the composition to be confirmed', (
      tester,
    ) async {
      final controller = TextEditingController();
      await pumpComposer(
        tester,
        controller: controller,
        mentionCandidates: candidates,
      );
      await tester.tap(find.byType(TextField));
      tester.testTextInput.updateEditingValue(
        const TextEditingValue(
          text: '@db',
          selection: TextSelection.collapsed(offset: 3),
          composing: TextRange(start: 0, end: 3),
        ),
      );
      await tester.pump();
      // Letters the IME may still rewrite list nothing.
      expect(find.text('db'), findsNothing);

      tester.testTextInput.updateEditingValue(
        const TextEditingValue(
          text: '@db',
          selection: TextSelection.collapsed(offset: 3),
        ),
      );
      await tester.pump();
      expect(find.text('db'), findsOneWidget);
    });

    testWidgets('the arrows stay with the input method during composition', (
      tester,
    ) async {
      final controller = TextEditingController();
      await pumpComposer(
        tester,
        controller: controller,
        mentionCandidates: candidates,
      );
      await tester.tap(find.byType(TextField));
      tester.testTextInput.updateEditingValue(
        const TextEditingValue(
          text: '@db\nxyz',
          selection: TextSelection.collapsed(offset: 3),
          composing: TextRange(start: 0, end: 3),
        ),
      );
      await tester.pump();

      // The IME walks its candidates with the arrows, so the field moves the
      // caret instead of the composer keeping the key for the menu.
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pump();
      expect(controller.selection.baseOffset, greaterThan(3));
    });

    testWidgets('Tab stays with the input method during composition', (
      tester,
    ) async {
      final controller = TextEditingController();
      await pumpComposer(
        tester,
        controller: controller,
        mentionCandidates: candidates,
      );
      await tester.tap(find.byType(TextField));
      tester.testTextInput.updateEditingValue(
        const TextEditingValue(
          text: '@db',
          selection: TextSelection.collapsed(offset: 3),
          composing: TextRange(start: 0, end: 3),
        ),
      );
      await tester.pump();

      await tester.sendKeyEvent(LogicalKeyboardKey.tab);
      await tester.pump();
      expect(controller.text, '@db');
    });

    testWidgets('Escape during composition does not dismiss the menu', (
      tester,
    ) async {
      final controller = TextEditingController();
      await pumpComposer(
        tester,
        controller: controller,
        mentionCandidates: candidates,
      );
      await tester.tap(find.byType(TextField));
      tester.testTextInput.updateEditingValue(
        const TextEditingValue(
          text: '@db',
          selection: TextSelection.collapsed(offset: 3),
          composing: TextRange(start: 0, end: 3),
        ),
      );
      await tester.pump();

      await tester.sendKeyEvent(LogicalKeyboardKey.escape);
      await tester.pump();
      tester.testTextInput.updateEditingValue(
        const TextEditingValue(
          text: '@db',
          selection: TextSelection.collapsed(offset: 3),
        ),
      );
      await tester.pump();
      // The IME dropped its own composition with Escape; the menu was never
      // dismissed for this token, so it is there once the text is confirmed.
      expect(find.text('db'), findsOneWidget);
    });

    testWidgets('Escape closes the menu and leaves the token alone', (
      tester,
    ) async {
      final controller = await typeAtSign(tester);
      await tester.sendKeyEvent(LogicalKeyboardKey.escape);
      await tester.pump();
      expect(find.text('web'), findsNothing);
      expect(controller.text, '@');
    });

    testWidgets('one already named is not listed again', (tester) async {
      await typeAtSign(tester);
      await tester.enterText(find.byType(TextField), '@db ');
      await tester.pump();
      // The menu closes with the trailing space, so nothing is listed at all
      // until another `@` is opened.
      expect(find.text('web'), findsNothing);
    });
  });

  testWidgets('a sent turn names the files it carried', (tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(
          body: AgentAttachmentChips(
            attachments: [
              AgentAttachment(name: 'app.log', content: 'boom'),
              AgentAttachment(
                name: 'shot.png',
                content: 'data:image/png;base64,cG5n',
                isImage: true,
              ),
            ],
          ),
        ),
      ),
    );
    await tester.pump();

    expect(find.text('app.log'), findsOneWidget);
    expect(find.text('shot.png'), findsOneWidget);
    expect(find.byIcon(Symbols.description), findsOneWidget);
    expect(find.byIcon(Symbols.image), findsOneWidget);
  });

  group('reasoning pill', () {
    /// The fill of a level's chip: the lit one wears the accent's tint, the
    /// rest stay transparent.
    Color chipColor(WidgetTester tester, String label) =>
        ((tester
                    .widget<AnimatedContainer>(
                      find
                          .ancestor(
                            of: find.text(label),
                            matching: find.byType(AnimatedContainer),
                          )
                          .first,
                    )
                    .decoration
                as BoxDecoration)
            .color)!;

    testWidgets('the untouched pill lights no level', (tester) async {
      await pumpComposer(tester, controller: TextEditingController());
      for (final level in [
        AgentReasoning.low,
        AgentReasoning.medium,
        AgentReasoning.high,
      ]) {
        expect(chipColor(tester, level.labelKey.tr()), Colors.transparent);
      }
    });

    testWidgets('choosing a level lights it and reports the choice', (
      tester,
    ) async {
      final chosen = <AgentReasoning>[];
      await pumpComposer(
        tester,
        controller: TextEditingController(),
        onReasoningChanged: chosen.add,
      );
      final scheme = Theme.of(tester.element(find.byType(AgentComposer)))
          .colorScheme;

      await tester.tap(find.text('agentReasoningHigh'.tr()));
      await tester.pumpAndSettle();

      expect(chosen, [AgentReasoning.high]);
      expect(
        chipColor(tester, 'agentReasoningHigh'.tr()),
        scheme.primaryContainer,
      );
      expect(chipColor(tester, 'agentReasoningLow'.tr()), Colors.transparent);
    });

    testWidgets('tapping the lit level returns to the model default', (
      tester,
    ) async {
      final chosen = <AgentReasoning>[];
      await pumpComposer(
        tester,
        controller: TextEditingController(),
        reasoning: AgentReasoning.high,
        onReasoningChanged: chosen.add,
      );

      await tester.tap(find.text('agentReasoningHigh'.tr()));
      await tester.pumpAndSettle();

      expect(chosen, [AgentReasoning.modelDefault]);
      expect(chipColor(tester, 'agentReasoningHigh'.tr()), Colors.transparent);
    });
  });

  testWidgets('hint text aligns vertically with the attach icon', (
    tester,
  ) async {
    final controller = TextEditingController();
    addTearDown(controller.dispose);
    await tester.pumpWidget(
      EasyLocalization(
        supportedLocales: const [Locale('en', 'US')],
        path: 'assets/translations',
        fallbackLocale: const Locale('en', 'US'),
        useFallbackTranslations: true,
        child: MaterialApp(
          theme: createMaidKitTheme(Brightness.dark),
          home: _Harness(
            controller: controller,
            attachments: const [],
            working: false,
            enabled: true,
            reasoning: AgentReasoning.modelDefault,
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final attachRect = tester.getRect(find.byIcon(Symbols.attach_file));
    final sendRect = tester.getRect(find.byIcon(Symbols.send));
    final hintRect = tester.getRect(find.text('agentPromptHint'.tr()));
    expect(
      (hintRect.center.dy - attachRect.center.dy).abs(),
      lessThanOrEqualTo(1.5),
    );
    expect(
      (hintRect.center.dy - sendRect.center.dy).abs(),
      lessThanOrEqualTo(1.5),
    );
  });
}

/// The chat page in miniature: it owns the attachment list, so a removal or a
/// pasted block is a real state change rather than a callback into nothing.
class _Harness extends StatefulWidget {
  const _Harness({
    required this.controller,
    required this.attachments,
    required this.working,
    required this.enabled,
    required this.reasoning,
    this.onReasoningChanged,
    this.onSubmit,
    this.onStop,
    this.mentionCandidates = const [],
  });

  final TextEditingController controller;
  final List<AgentAttachment> attachments;
  final bool working;
  final bool enabled;
  final AgentReasoning reasoning;
  final ValueChanged<AgentReasoning>? onReasoningChanged;
  final VoidCallback? onSubmit;
  final VoidCallback? onStop;

  /// The resources an `@` may name; each test decides what the menu offers.
  final List<AgentMention> mentionCandidates;

  @override
  State<_Harness> createState() => _HarnessState();
}

class _HarnessState extends State<_Harness> {
  late final List<AgentAttachment> _attachments = [...widget.attachments];
  late final List<AgentMention> _mentions = [];
  late AgentReasoning _reasoning = widget.reasoning;
  final _focusNode = FocusNode();

  @override
  void dispose() {
    _focusNode.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    body: AgentComposer(
      controller: widget.controller,
      focusNode: _focusNode,
      attachments: _attachments,
      working: widget.working,
      enabled: widget.enabled,
      reasoning: _reasoning,
      onReasoningChanged: (reasoning) {
        setState(() => _reasoning = reasoning);
        widget.onReasoningChanged?.call(reasoning);
      },
      onAttach: () {},
      onAttachText: (text) => setState(
        () => _attachments.add(
          AgentAttachment.text(text, name: 'agentPastedText'.tr()),
        ),
      ),
      onEditAttachment: (_) {},
      onRemoveAttachment: (index) =>
          setState(() => _attachments.removeAt(index)),
      mentionCandidates: widget.mentionCandidates,
      mentions: _mentions,
      onMentionAdded: (mention) => setState(() => _mentions.add(mention)),
      onMentionRemoved: (index) => setState(() => _mentions.removeAt(index)),
      onSubmit: widget.onSubmit ?? () {},
      onStop: widget.onStop ?? () {},
    ),
  );
}
