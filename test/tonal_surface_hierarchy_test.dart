import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/island_section.dart';
import 'package:maid_kit/shared/presentation/panel.dart';
import 'package:maid_kit/theme.dart';

void main() {
  for (final brightness in Brightness.values) {
    group('tonal surface hierarchy (${brightness.name})', () {
      test('all five surfaceContainer tiers are distinct', () {
        final scheme = createMaidKitTheme(brightness).colorScheme;
        final tiers = [
          scheme.surfaceContainerLowest,
          scheme.surfaceContainerLow,
          scheme.surfaceContainer,
          scheme.surfaceContainerHigh,
          scheme.surfaceContainerHighest,
        ];
        expect(tiers.toSet().length, 5);
      });

      testWidgets(
        'MaidKitPanel keeps surfaceContainerLowest intact and steps cards to surfaceContainer',
        (tester) async {
          final baseTheme = createMaidKitTheme(brightness);
          late ThemeData insidePanel;

          await tester.pumpWidget(
            MaterialApp(
              theme: baseTheme,
              home: MaidKitPanel(
                child: Builder(
                  builder: (context) {
                    insidePanel = Theme.of(context);
                    return const SizedBox.shrink();
                  },
                ),
              ),
            ),
          );

          expect(
            insidePanel.scaffoldBackgroundColor,
            baseTheme.colorScheme.surfaceContainerLow,
          );
          expect(
            insidePanel.colorScheme.surfaceContainerLowest,
            baseTheme.colorScheme.surfaceContainerLowest,
          );
          expect(
            insidePanel.cardTheme.color,
            baseTheme.colorScheme.surfaceContainer,
          );
        },
      );

      testWidgets(
        'MaidKitTonalSurface cascades card, input and chip tones to avoid same-on-same',
        (tester) async {
          final baseTheme = createMaidKitTheme(brightness);
          final scheme = baseTheme.colorScheme;
          late ThemeData level1Theme;
          late ThemeData level2Theme;

          await tester.pumpWidget(
            MaterialApp(
              theme: baseTheme,
              home: MaidKitPanel(
                child: MaidKitTonalSurface(
                  child: Builder(
                    builder: (context) {
                      level1Theme = Theme.of(context);
                      return MaidKitTonalSurface(
                        child: Builder(
                          builder: (context) {
                            level2Theme = Theme.of(context);
                            return const SizedBox.shrink();
                          },
                        ),
                      );
                    },
                  ),
                ),
              ),
            ),
          );

          // Level 1 panel paints surfaceContainer and steps descendants to surfaceContainerHigh.
          expect(level1Theme.cardTheme.color, scheme.surfaceContainerHigh);
          expect(
            level1Theme.inputDecorationTheme.fillColor,
            scheme.surfaceContainerHigh,
          );
          expect(
            level1Theme.chipTheme.backgroundColor,
            scheme.surfaceContainerHigh,
          );

          // Level 2 nested surface paints surfaceContainerHigh and steps descendants to surfaceContainerHighest.
          expect(level2Theme.cardTheme.color, scheme.surfaceContainerHighest);
          expect(
            level2Theme.inputDecorationTheme.fillColor,
            scheme.surfaceContainerHighest,
          );
          expect(
            level2Theme.chipTheme.backgroundColor,
            scheme.surfaceContainerHighest,
          );
        },
      );
    });
  }
}
