# The iOS side of the Clearlook Flutter plugin: the method channel dev.clearlook/sdk on top of the
# Clearlook iOS SDK, which is copied into clearlook/Sources by sync-core.sh (no other dependencies).
Pod::Spec.new do |s|
  s.name             = 'clearlook'
  s.version          = '0.0.3'
  s.summary          = 'Privacy-first app analytics, crashes and contact taps for Flutter.'
  s.description      = 'Clearlook for Flutter on iOS: events, screens, crashes, app hangs and contact taps. No advertising ID, no device ID.'
  s.homepage         = 'https://clearlook.dev'
  s.license          = { :type => 'MIT', :file => '../LICENSE' }
  s.author           = { 'Clearlook' => 'hello@clearlook.dev' }
  s.source           = { :path => '.' }
  s.source_files     = 'clearlook/Sources/**/*.{swift,c,h}'
  s.public_header_files = 'clearlook/Sources/ClearlookCrashC/include/*.h'
  s.resource_bundles = { 'clearlook_privacy' => ['clearlook/Sources/clearlook/PrivacyInfo.xcprivacy'] }
  s.dependency 'Flutter'
  s.platform         = :ios, '15.0'
  s.swift_version    = '5.0'
  s.frameworks       = 'Compression', 'Network'
  s.pod_target_xcconfig = { 'SWIFT_OPTIMIZATION_LEVEL[config=Release]' => '-Osize', 'GCC_OPTIMIZATION_LEVEL[config=Release]' => 's', 'DEFINES_MODULE' => 'YES', 'EXCLUDED_ARCHS[sdk=iphonesimulator*]' => 'i386' }
end
