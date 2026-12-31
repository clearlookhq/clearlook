import Clearlook
import SwiftUI
import UIKit

/// Clearlook sample: SwiftUI screens with .clearlookScreen, a UIKit screen picked up on its own,
/// and buttons for an event, a WhatsApp link, a test crash and a 3 second main-thread block.
///
/// Point it at your server with the scheme's environment: CLEARLOOK_KEY and CLEARLOOK_HOST
/// (simctl: SIMCTL_CHILD_CLEARLOOK_KEY=... xcrun simctl launch booted dev.clearlook.example).
@main
struct ExampleApp: App {
    init() {
        let env = ProcessInfo.processInfo.environment
        let key = env["CLEARLOOK_KEY"] ?? "pk_live_your_key"
        let host = env["CLEARLOOK_HOST"] ?? "http://127.0.0.1:8100"
        let t0 = Date()
        Clearlook.start(key: key, options: .init(host: host, flushIntervalSec: 10, debug: true))
        NSLog("ClearlookExample: start() took %.3f ms", Date().timeIntervalSince(t0) * 1000)
        if CommandLine.arguments.contains("-autorun") { Demo.autorun() }
    }

    var body: some Scene {
        WindowGroup { HomeView().clearlookScreen("Home") }
    }
}

enum Demo {
    static func track() {
        Clearlook.track("order_placed", ["value": 5000, "currency": "NGN", "items": 3])
    }

    static func whatsapp() {
        // through UIApplication.open: the SDK sees the tap and records channel "whatsapp" only
        if let url = URL(string: "https://wa.me/2348000000000?text=Hello%20from%20the%20example") {
            UIApplication.shared.open(url)
        }
    }

    static func blockMainThread() {
        Thread.sleep(forTimeInterval: 3) // an app hang: reported once, with the main thread's stack
    }

    static func crash() {
        Clearlook.testCrash()
    }

    /// For headless checks: run every button in order, then send.
    static func autorun() {
        let args = CommandLine.arguments
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) {
            track()
            Clearlook.screen("Checkout")
            whatsapp()
            Clearlook.captureError(NSError(domain: "dev.clearlook.example", code: 42, userInfo: [NSLocalizedDescriptionKey: "Card declined"]), ["step": "pay"])
            if args.contains("-hang") { blockMainThread() }
            DispatchQueue.main.asyncAfter(deadline: .now() + 1) {
                Clearlook.flush()
                if args.contains("-crash") {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 2) { crash() }
                }
            }
        }
    }
}

struct HomeView: View {
    @State private var showUIKit = false

    var body: some View {
        NavigationView {
            List {
                Section("Analytics") {
                    Button("Track an event") { Demo.track() }
                    Button("Open a WhatsApp link") { Demo.whatsapp() }
                    NavigationLink("Settings (SwiftUI screen)") { SettingsView().clearlookScreen("Settings") }
                    Button("Open a UIKit screen") { showUIKit = true }
                }
                Section("Crashes") {
                    Button("Block the main thread for 3 s") { Demo.blockMainThread() }
                    Button("Test crash", role: .destructive) { Demo.crash() }
                }
                Section {
                    Button("Send now") { Clearlook.flush() }
                }
            }
            .navigationTitle("Clearlook")
        }
        .sheet(isPresented: $showUIKit) { CheckoutScreen() }
    }
}

struct SettingsView: View {
    @State private var optedOut = Clearlook.isOptedOut()

    var body: some View {
        Form {
            Toggle("Share anonymous usage data", isOn: Binding(get: { !optedOut }, set: { on in
                on ? Clearlook.optIn() : Clearlook.optOut()
                optedOut = !on
            }))
        }
        .navigationTitle("Settings")
    }
}

/// A UIKit screen: Clearlook records it as "CheckoutViewController" without any code.
struct CheckoutScreen: UIViewControllerRepresentable {
    func makeUIViewController(context: Context) -> UINavigationController {
        UINavigationController(rootViewController: CheckoutViewController())
    }

    func updateUIViewController(_ vc: UINavigationController, context: Context) {}
}

final class CheckoutViewController: UIViewController {
    override func viewDidLoad() {
        super.viewDidLoad()
        title = "Checkout"
        view.backgroundColor = .systemBackground
        let pay = UIButton(type: .system, primaryAction: UIAction(title: "Pay") { _ in
            Clearlook.track("payment_started", ["method": "card"])
        })
        let call = UIButton(type: .system, primaryAction: UIAction(title: "Call the shop") { _ in
            if let url = URL(string: "tel:+2348000000000") { Clearlook.open(url) }
        })
        let stack = UIStackView(arrangedSubviews: [pay, call])
        stack.axis = .vertical
        stack.spacing = 16
        stack.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(stack)
        NSLayoutConstraint.activate([stack.centerXAnchor.constraint(equalTo: view.centerXAnchor), stack.centerYAnchor.constraint(equalTo: view.centerYAnchor)])
    }
}
