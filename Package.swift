// swift-tools-version: 5.9
import PackageDescription
let package = Package(
    name: "ClipBridge", platforms: [.macOS(.v14)],
    targets: [
        .executableTarget(name: "ClipBridge"),
        .testTarget(name: "ClipBridgeTests", dependencies: ["ClipBridge"])
    ]
)
