import 'package:material_ui/material_ui.dart';

import '../core/app_config.dart';
import '../features/account/account_controller.dart';
import '../features/catalog/catalog_controller.dart';
import '../features/localization/localization_controller.dart';
import '../features/settings/settings_screen.dart';
import '../features/updates/update_controller.dart';
import '../features/vpn/vpn_controller.dart';
import 'home_screen.dart';
import 'layout_detector.dart';

/// Adaptive application shell: BottomNavigationBar (Mobile), NavigationRail
/// (Desktop) and a large-focus Leanback layout for Android TV.
class AppShell extends StatefulWidget {
  const AppShell({
    super.key,
    required this.updateController,
    required this.vpnController,
    required this.accountController,
    this.localizationController,
    this.catalogController,
    this.isTvOverride,
  });

  final UpdateController updateController;
  final VpnController vpnController;
  final AccountController accountController;
  final LocalizationController? localizationController;
  final CatalogController? catalogController;
  final bool? isTvOverride;

  @override
  State<AppShell> createState() => _AppShellState();
}

class _AppShellState extends State<AppShell> {
  int _index = 0;

  static const _destinations =
      <({String label, IconData icon, IconData selectedIcon})>[
        (
          label: 'Главная',
          icon: Icons.movie_outlined,
          selectedIcon: Icons.movie,
        ),
        (
          label: 'Настройки',
          icon: Icons.settings_outlined,
          selectedIcon: Icons.settings,
        ),
      ];

  void _select(int index) {
    if (_index == index) return;
    setState(() => _index = index);
  }

  @override
  Widget build(BuildContext context) {
    final isTv = widget.isTvOverride ?? AppConfig.isTvVariant;
    return LayoutBuilder(
      builder: (context, constraints) {
        final device = LayoutDetector.detect(
          size: constraints.biggest,
          isTv: isTv,
        );
        final body = IndexedStack(
          index: _index,
          children: [
            HomeScreen(
              onOpenSettings: () => _select(1),
              catalogController: widget.catalogController,
              localizationController: widget.localizationController,
            ),
            SettingsScreen(
              updateController: widget.updateController,
              vpnController: widget.vpnController,
              accountController: widget.accountController,
              localizationController: widget.localizationController,
            ),
          ],
        );

        switch (device) {
          case DeviceType.mobile:
            return Scaffold(
              appBar: AppBar(
                title: const Text('OmniCinema'),
                centerTitle: false,
              ),
              body: SafeArea(child: body),
              bottomNavigationBar: NavigationBar(
                selectedIndex: _index,
                onDestinationSelected: _select,
                destinations: [
                  for (final item in _destinations)
                    NavigationDestination(
                      icon: Icon(item.icon),
                      selectedIcon: Icon(item.selectedIcon),
                      label: item.label,
                    ),
                ],
              ),
            );
          case DeviceType.desktop:
            return Scaffold(
              body: SafeArea(
                child: Row(
                  children: [
                    NavigationRail(
                      selectedIndex: _index,
                      onDestinationSelected: _select,
                      extended: constraints.maxWidth >= 1200,
                      labelType: constraints.maxWidth >= 1200
                          ? NavigationRailLabelType.none
                          : NavigationRailLabelType.all,
                      leading: const Padding(
                        padding: EdgeInsets.symmetric(vertical: 16),
                        child: Icon(Icons.theaters, size: 32),
                      ),
                      destinations: [
                        for (final item in _destinations)
                          NavigationRailDestination(
                            icon: Icon(item.icon),
                            selectedIcon: Icon(item.selectedIcon),
                            label: Text(item.label),
                          ),
                      ],
                    ),
                    const VerticalDivider(width: 1),
                    Expanded(
                      child: ConstrainedBox(
                        constraints: const BoxConstraints(maxWidth: 1240),
                        child: body,
                      ),
                    ),
                  ],
                ),
              ),
            );
          case DeviceType.tv:
            return Scaffold(
              body: SafeArea(
                child: Row(
                  children: [
                    NavigationRail(
                      selectedIndex: _index,
                      onDestinationSelected: _select,
                      extended: true,
                      minExtendedWidth: 240,
                      labelType: NavigationRailLabelType.none,
                      leading: const Padding(
                        padding: EdgeInsets.symmetric(vertical: 24),
                        child: Icon(Icons.theaters, size: 44),
                      ),
                      destinations: [
                        for (final item in _destinations)
                          NavigationRailDestination(
                            icon: Icon(item.icon, size: 34),
                            selectedIcon: Icon(item.selectedIcon, size: 34),
                            label: Text(
                              item.label,
                              style: const TextStyle(fontSize: 22),
                            ),
                          ),
                      ],
                    ),
                    const VerticalDivider(width: 1),
                    Expanded(child: body),
                  ],
                ),
              ),
            );
        }
      },
    );
  }
}
