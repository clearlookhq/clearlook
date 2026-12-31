// swift-tools-version: 5.9
// The Flutter plugin for Swift Package Manager builds. CocoaPods builds use ../clearlook.podspec
// with the same sources. The SDK under Sources/clearlook/Core and Sources/ClearlookCrashC is a copy
// of sdk/ios (run ../sync-core.sh after changing it).
import PackageDescription

let package = Package(
    name: "clearlook",
    platforms: [.iOS("15.0")],
    products: [.library(name: "clearlook", targets: ["clearlook"])],
    dependencies: [
        .package(name: "FlutterFramework", path: "../FlutterFramework"),
    ],
    targets: [
        .target(name: "ClearlookCrashC", path: "Sources/ClearlookCrashC"),
        .target(
            name: "clearlook",
            dependencies: [
                "ClearlookCrashC",
                .product(name: "FlutterFramework", package: "FlutterFramework"),
            ],
            path: "Sources/clearlook",
            resources: [.process("PrivacyInfo.xcprivacy")]
        ),
    ]
)
