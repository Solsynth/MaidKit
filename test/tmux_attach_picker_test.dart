// Which sessions the attach picker offers, and which name a fresh terminal
// takes. Opening a terminal on a host that already runs tmux sessions is a
// choice - join one, or start another - so every listed session is offered and
// only a single detached session is resumed without asking.
import 'package:flutter_test/flutter_test.dart';

import 'package:maid_kit/servers/tmux_sessions.dart';

TmuxSessionInfo _session(String name, {int attached = 0}) => TmuxSessionInfo(
  name: name,
  windows: 1,
  createdAt: DateTime.utc(2026, 1, 1),
  attached: attached,
);

void main() {
  _candidateTests();
  _freshNameTests();
}

void _candidateTests() {
  test('every listed session is offered, MaidKit\'s own included', () {
    final offered = tmuxSessionCandidateNames([
      _session('maidkit-build-host', attached: 1),
      _session('work'),
    ]);
    expect(offered, ['maidkit-build-host', 'work']);
  });

  test(
    'a session mounted as a tab is offered even when tmux calls it gone',
    () {
      // The tab still holds the session; hiding it would let a new terminal
      // silently reuse the name.
      final offered = tmuxSessionCandidateNames(
        const [],
        openSessions: {'maidkit-build-host'},
      );
      expect(offered, ['maidkit-build-host']);
    },
  );

  test('a listed session is not repeated because a tab shows it', () {
    final offered = tmuxSessionCandidateNames(
      [_session('work')],
      openSessions: {'work'},
    );
    expect(offered, ['work']);
  });

  test('an empty host offers nothing', () {
    expect(tmuxSessionCandidateNames(const []), isEmpty);
  });
}

void _freshNameTests() {
  test('a detached session keeps its name, so it is resumed', () {
    expect(
      nextTmuxSessionName(
        base: 'maidkit-build-host',
        existing: [_session('maidkit-build-host')],
      ),
      'maidkit-build-host',
    );
  });

  test('an attached session is never joined by a new terminal', () {
    // `new-session -A` would drop the new tab into that live session, and both
    // views would then share one pane size and one scrollback.
    expect(
      nextTmuxSessionName(
        base: 'maidkit-build-host',
        existing: [_session('maidkit-build-host', attached: 1)],
      ),
      'maidkit-build-host-2',
    );
  });

  test('a session already mounted as a tab is not reused', () {
    // A dropped channel leaves tmux reporting the session detached, but the
    // tab still owns it.
    expect(
      nextTmuxSessionName(
        base: 'maidkit-build-host',
        existing: [_session('maidkit-build-host')],
        inUse: {'maidkit-build-host'},
      ),
      'maidkit-build-host-2',
    );
  });

  test('a taken suffix is skipped rather than reused', () {
    expect(
      nextTmuxSessionName(
        base: 'maidkit-build-host',
        existing: [
          _session('maidkit-build-host', attached: 1),
          _session('maidkit-build-host-2', attached: 1),
          // A detached session still owns its name: reusing it would attach to
          // that session instead of creating another terminal.
          _session('maidkit-build-host-3'),
        ],
      ),
      'maidkit-build-host-4',
    );
  });

  test('a free name is used as-is', () {
    expect(
      nextTmuxSessionName(base: 'maidkit-build-host', existing: const []),
      'maidkit-build-host',
    );
  });
}
