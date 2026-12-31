// swift-tools-version: 5.9
// @clearlookhq/capacitor for Swift Package Manager (Capacitor 6 and 7). CocoaPods builds use
// ClearlookCapacitor.podspec with the same sources. ios/Sources/ClearlookPlugin/Core and
// ios/Sources/ClearlookCrashC are a copy of sdk/ios (run sync-core.sh after changing it).
import PackageDescription

let package = Package(
    name: "ClearlookCapacitor",
    platforms: [.iOS(.v15)],
    products: [
        .library(name: "ClearlookCapacitor", targets: ["ClearlookPlugin"]),
    ],
    dependencies: [
        .package(url: "https://github.com/ionic-team/capacitor-swift-pm.git", "6.0.0"..<"8.0.0"),
    ],
    targets: [
        // the few lines that run while the app is dying: async-signal-safe C
        .target(name: "ClearlookCrashC", path: "ios/Sources/ClearlookCrashC"),
        .target(
            name: "ClearlookPlugin",
            dependencies: [
                "ClearlookCrashC",
                .product(name: "Capacitor", package: "capacitor-swift-pm"),
                .product(name: "Cordova", package: "capacitor-swift-pm"),
            ],
            path: "ios/Sources/ClearlookPlugin",
            resources: [.copy("PrivacyInfo.xcprivacy")]
        ),
    ]
)
