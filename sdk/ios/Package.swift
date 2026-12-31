// swift-tools-version:5.9
import PackageDescription

let package = Package(
    name: "Clearlook",
    platforms: [.iOS(.v15), .macOS(.v12)],
    products: [
        .library(name: "Clearlook", targets: ["Clearlook"]),
    ],
    targets: [
        // the few lines that run while the app is dying: async-signal-safe C
        .target(name: "ClearlookCrashC", path: "Sources/ClearlookCrashC"),
        .target(
            name: "Clearlook",
            dependencies: ["ClearlookCrashC"],
            path: "Sources/Clearlook",
            resources: [.copy("PrivacyInfo.xcprivacy")]
        ),
        .testTarget(name: "ClearlookTests", dependencies: ["Clearlook"], path: "Tests/ClearlookTests"),
    ]
)
