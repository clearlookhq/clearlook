Pod::Spec.new do |s|
  s.name             = 'Clearlook'
  s.version          = '0.0.3'
  s.summary          = 'Privacy-first app analytics, crashes and contact taps for iOS.'
  s.description      = 'Events, screens, sessions, crashes, app hangs, out-of-memory ends and contact taps. No advertising ID, no device ID, no tracking prompt.'
  s.homepage         = 'https://clearlook.dev'
  s.license          = { :type => 'MIT', :file => 'LICENSE' }
  s.author           = { 'Clearlook' => 'hello@clearlook.dev' }
  s.source           = { :git => 'https://github.com/clearlookhq/clearlook-ios.git', :tag => s.version.to_s }
  s.platform         = :ios, '15.0'
  s.swift_version    = '5.0'
  s.source_files     = 'Sources/Clearlook/**/*.swift', 'Sources/ClearlookCrashC/**/*.{c,h}'
  s.public_header_files = 'Sources/ClearlookCrashC/include/*.h'
  s.resource_bundles = { 'Clearlook_Privacy' => ['Sources/Clearlook/PrivacyInfo.xcprivacy'] }
  s.frameworks       = 'Compression', 'Network'
  s.pod_target_xcconfig = { 'SWIFT_OPTIMIZATION_LEVEL[config=Release]' => '-Osize', 'GCC_OPTIMIZATION_LEVEL[config=Release]' => 's', 'DEFINES_MODULE' => 'YES' }
end
