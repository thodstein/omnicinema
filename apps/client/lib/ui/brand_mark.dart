import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

/// Vector brand mark of OmniCinema: a clapperboard with an open striped
/// clapper bar, a film sprocket row and a golden play button.
///
/// Painted with [CustomPaint] so it stays crisp from the 24 px app-bar slot
/// up to the TV screensaver and never depends on bundled bitmap assets. The
/// geometry mirrors the launcher icon (`assets`/Android adaptive icon),
/// keeping one visual identity across the OS chrome and the app UI.
class OmniBrandMark extends StatelessWidget {
  const OmniBrandMark({
    super.key,
    this.size = 40,
    this.semanticsLabel = 'Логотип OmniCinema',
  });

  /// Side length of the square mark in logical pixels.
  final double size;

  /// Accessibility label announced for the mark.
  final String semanticsLabel;

  @override
  Widget build(BuildContext context) {
    return Semantics(
      label: semanticsLabel,
      image: true,
      child: SizedBox.square(
        dimension: size,
        child: const CustomPaint(painter: _ClapperboardPainter()),
      ),
    );
  }
}

class _ClapperboardPainter extends CustomPainter {
  const _ClapperboardPainter();

  static const _gold = Color(0xFFFFC857);
  static const _goldLight = Color(0xFFFFE9A8);
  static const _goldDeep = Color(0xFFE8AE42);
  static const _ink = Color(0xFF0B1022);

  @override
  void paint(Canvas canvas, Size size) {
    final scale = size.shortestSide / 1024.0;
    canvas.save();
    canvas.translate(size.width / 2, size.height / 2);
    canvas.scale(scale);
    // Same geometry as the 1024 px master icon: rotate the whole clapper
    // around the centre of the grid.
    canvas.translate(-512, -512);
    canvas.rotate(-6 * math.pi / 180);

    _paintBoard(canvas);
    _paintPlayButton(canvas);
    _paintLowerBar(canvas);
    _paintUpperBar(canvas);
    _paintHinge(canvas);

    canvas.restore();
  }

  void _paintBoard(Canvas canvas) {
    final board = RRect.fromRectAndRadius(
      const Rect.fromLTWH(196, 478, 632, 362),
      const Radius.circular(58),
    );
    final fill = LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: const [Color(0xFF26314F), Color(0xFF141B30), Color(0xFF0A0F1E)],
      stops: const [0, 0.5, 1],
    ).createShader(board.outerRect);
    canvas.drawRRect(board, Paint()..shader = fill);

    final shine = LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: const [Color(0x42FFFFFF), Color(0x00FFFFFF)],
      stops: const [0, 0.45],
    ).createShader(board.outerRect);
    canvas.drawRRect(board, Paint()..shader = shine);

    canvas.save();
    canvas.clipRRect(board);
    final hole = Paint()..color = _gold.withValues(alpha: 0.9);
    for (var i = 0; i < 8; i++) {
      canvas.drawRRect(
        RRect.fromRectAndRadius(
          Rect.fromLTWH(236 + i * 68.0, 778, 34, 26),
          const Radius.circular(8),
        ),
        hole,
      );
    }
    canvas.drawRect(
      const Rect.fromLTWH(196, 472, 632, 14),
      Paint()..color = const Color(0x47000000),
    );
    canvas.restore();

    canvas.drawRRect(
      board,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 6
        ..color = const Color(0x42FFFFFF),
    );
  }

  void _paintPlayButton(Canvas canvas) {
    const center = Offset(512, 634);
    canvas.drawCircle(
      center,
      106,
      Paint()
        ..color = const Color(0x477C5CFF)
        ..maskFilter = const MaskFilter.blur(BlurStyle.normal, 22),
    );
    canvas.drawCircle(
      center,
      100,
      Paint()..color = _ink.withValues(alpha: 0.72),
    );
    final ring = SweepGradient(
      colors: const [Color(0xFFA78BFA), Color(0xFF22D3EE), Color(0xFFA78BFA)],
    ).createShader(Rect.fromCircle(center: center, radius: 100));
    canvas.drawCircle(
      center,
      100,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 7
        ..shader = ring,
    );

    final triangle = Path()
      ..moveTo(478, 574)
      ..lineTo(478, 694)
      ..lineTo(586, 634)
      ..close();
    final fill = LinearGradient(
      begin: Alignment.topLeft,
      end: Alignment.bottomRight,
      colors: const [_goldLight, _gold, Color(0xFFFF8A3D)],
      stops: const [0, 0.45, 1],
    ).createShader(const Rect.fromLTWH(478, 574, 108, 120));
    canvas.drawPath(triangle, Paint()..shader = fill);
    canvas.drawPath(
      triangle,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 10
        ..strokeJoin = StrokeJoin.round
        ..color = _goldLight,
    );
  }

  void _paintLowerBar(Canvas canvas) {
    final bar = RRect.fromRectAndRadius(
      const Rect.fromLTWH(196, 414, 632, 104),
      const Radius.circular(36),
    );
    canvas.save();
    canvas.clipRRect(bar);
    _paintStripes(
      canvas,
      const Rect.fromLTWH(196, 414, 632, 104),
      background: const Color(0xFF141A2C),
      stripe: _gold,
    );
    canvas.drawRect(
      const Rect.fromLTWH(196, 414, 632, 30),
      Paint()..color = const Color(0x1FFFFFFF),
    );
    canvas.drawRect(
      const Rect.fromLTWH(196, 492, 632, 30),
      Paint()..color = const Color(0x40000000),
    );
    canvas.restore();
    canvas.drawRRect(
      bar,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 6
        ..color = _goldLight.withValues(alpha: 0.75),
    );
  }

  void _paintUpperBar(Canvas canvas) {
    canvas.save();
    canvas.translate(214, 458);
    canvas.rotate(-15 * math.pi / 180);
    canvas.translate(-214, -458);
    final bar = RRect.fromRectAndRadius(
      const Rect.fromLTWH(196, 322, 632, 104),
      const Radius.circular(36),
    );
    canvas.save();
    canvas.clipRRect(bar);
    _paintStripes(
      canvas,
      const Rect.fromLTWH(196, 322, 632, 104),
      background: const Color(0xFF10162A),
      stripe: _goldDeep,
    );
    canvas.drawRect(
      const Rect.fromLTWH(196, 322, 632, 30),
      Paint()..color = const Color(0x2EFFFFFF),
    );
    canvas.drawRect(
      const Rect.fromLTWH(196, 400, 632, 28),
      Paint()..color = const Color(0x3D000000),
    );
    canvas.restore();
    canvas.drawRRect(
      bar,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 6
        ..color = _goldLight.withValues(alpha: 0.85),
    );
    canvas.drawCircle(const Offset(226, 374), 14, Paint()..color = _ink);
    canvas.drawCircle(
      const Offset(226, 374),
      14,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 5
        ..color = _goldLight,
    );
    canvas.restore();
  }

  void _paintHinge(Canvas canvas) {
    canvas.drawCircle(const Offset(214, 460), 26, Paint()..color = _ink);
    canvas.drawCircle(
      const Offset(214, 460),
      22,
      Paint()
        ..style = PaintingStyle.stroke
        ..strokeWidth = 8
        ..color = _gold,
    );
    canvas.drawCircle(const Offset(214, 460), 8, Paint()..color = _goldLight);
  }

  /// Diagonal clapper stripes (32°, 104 px period) clipped to [bar].
  void _paintStripes(
    Canvas canvas,
    Rect bar, {
    required Color background,
    required Color stripe,
  }) {
    canvas.drawRect(bar, Paint()..color = background);
    canvas.save();
    canvas.translate(bar.left, bar.top);
    canvas.rotate(32 * math.pi / 180);
    final paint = Paint()..color = stripe;
    final span = bar.width + bar.height * 2;
    var x = -bar.height;
    while (x < span) {
      canvas.drawRect(Rect.fromLTWH(x, -bar.height, 52, bar.height * 3), paint);
      x += 104;
    }
    canvas.restore();
  }

  @override
  bool shouldRepaint(covariant _ClapperboardPainter oldDelegate) => false;
}
