import SwiftUI

final class AppDelegate: NSObject, NSApplicationDelegate {
    /// Closing the window keeps the menu-bar item (and the app) alive.
    func applicationShouldTerminateAfterLastWindowClosed(_: NSApplication) -> Bool {
        false
    }
}

@main
struct BlockerApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @StateObject private var model = AppModel()

    var body: some Scene {
        Window("BlockerD", id: "main") {
            MainView()
                .environmentObject(model)
        }
        .defaultSize(width: 1120, height: 740)
        .defaultPosition(.center)
        .windowResizability(.contentMinSize)
        .windowStyle(.hiddenTitleBar)

        Settings {
            SettingsWindowContainer()
                .environmentObject(model)
        }

        MenuBarExtra {
            MenuContent().environmentObject(model)
        } label: {
            Image(systemName: model.healthy ? "shield.lefthalf.filled" : "shield.slash")
        }
    }
}
