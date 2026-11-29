<?php
// Removing the plugin removes its settings; your analytics data stays on your analytics server.
defined( 'WP_UNINSTALL_PLUGIN' ) || exit;
delete_option( 'platform_analytics' );
