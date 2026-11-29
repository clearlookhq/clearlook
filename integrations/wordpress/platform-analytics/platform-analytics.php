<?php
/**
 * Plugin Name:       Clearlook Analytics
 * Description:       Privacy-friendly analytics for your site. Click Connect, approve, done: no code, no keys to copy.
 * Version:           0.1.0
 * Requires at least: 6.3
 * Requires PHP:      7.4
 * Author:            Platform
 * License:           MIT
 * Text Domain:       platform-analytics
 */

/*
 * How it works (PRD 34.3, RP-17)
 *
 *   Connect      a popup opens your analytics address; you pick the project and approve
 *   Back here    the popup returns with a one-time code; this server swaps it, with a
 *                secret only it holds (PKCE), for the project's write key
 *   Your site    every page gets the tracking script; the toggles add outbound links,
 *                downloads, forms, 404 pages and WooCommerce orders
 *
 * The write key is public by design (it can only send visits), so it is kept as a plain option.
 */

defined( 'ABSPATH' ) || exit;

const PA_NAME    = 'Clearlook';            // the product's name, in one place
const PA_OPTION  = 'platform_analytics';
const PA_SLUG    = 'platform-analytics';
const PA_VERSION = '0.1.0';

// a copy downloaded from your analytics server names it here, so Connect needs no typing
if ( is_readable( __DIR__ . '/host.php' ) ) {
	require_once __DIR__ . '/host.php';
}

/* ── settings ─────────────────────────────────────────── */

function pa_settings() {
	$s = get_option( PA_OPTION, array() );
	return wp_parse_args(
		is_array( $s ) ? $s : array(),
		array(
			'host'         => defined( 'PLATFORM_ANALYTICS_HOST' ) ? PLATFORM_ANALYTICS_HOST : '',
			'key'          => '',
			'script'       => '',
			'project_id'   => 0,
			'project_name' => '',
			'dashboard'    => '',
			'outbound'     => true,
			'downloads'    => true,
			'forms'        => false,
			'not_found'    => true,
			'woo'          => true,
			'skip_admins'  => true,
		)
	);
}

function pa_save( array $changes ) {
	update_option( PA_OPTION, array_merge( pa_settings(), $changes ), true );
}

function pa_connected() {
	$s = pa_settings();
	return '' !== $s['key'] && '' !== $s['script'];
}

function pa_page_url( array $args = array() ) {
	return add_query_arg( $args, admin_url( 'options-general.php?page=' . PA_SLUG ) );
}

/** https only, except for a server on this machine (testing) */
function pa_clean_host( $raw ) {
	$raw = trim( (string) $raw );
	if ( '' === $raw ) {
		return '';
	}
	if ( false === strpos( $raw, '://' ) ) {
		$raw = 'https://' . $raw;
	}
	$p = wp_parse_url( $raw );
	if ( empty( $p['host'] ) || empty( $p['scheme'] ) ) {
		return '';
	}
	$local = in_array( $p['host'], array( 'localhost', '127.0.0.1', '::1' ), true ) || substr( $p['host'], -10 ) === '.localhost';
	if ( 'https' !== $p['scheme'] && ! ( 'http' === $p['scheme'] && $local ) ) {
		return '';
	}
	return $p['scheme'] . '://' . $p['host'] . ( isset( $p['port'] ) ? ':' . $p['port'] : '' );
}

function pa_b64url( $bytes ) {
	return rtrim( strtr( base64_encode( $bytes ), '+/', '-_' ), '=' );
}

function pa_shop() {
	return class_exists( 'WooCommerce' ) && function_exists( 'get_woocommerce_currency' );
}

/* ── connect: start (a form post, opened in the popup) ── */

add_action( 'admin_post_pa_connect', 'pa_connect_start' );
function pa_connect_start() {
	if ( ! current_user_can( 'manage_options' ) ) {
		wp_die( esc_html__( 'You need to be an administrator to connect analytics.', 'platform-analytics' ), 403 );
	}
	check_admin_referer( 'pa_connect' );
	$host = pa_clean_host( isset( $_POST['host'] ) ? wp_unslash( $_POST['host'] ) : '' ); // phpcs:ignore WordPress.Security.ValidatedSanitizedInput
	if ( '' === $host ) {
		wp_safe_redirect( pa_page_url( array( 'pa_error' => 'host' ) ) );
		exit;
	}
	$verifier = pa_b64url( random_bytes( 48 ) );
	$state    = pa_b64url( random_bytes( 24 ) );
	set_transient(
		'pa_connect_' . get_current_user_id(),
		array( 'verifier' => $verifier, 'state' => $state, 'host' => $host ),
		15 * MINUTE_IN_SECONDS
	);
	$args = array(
		'app'       => 'wordpress',
		'site'      => home_url( '/' ),
		'return'    => pa_page_url( array( 'pa_return' => '1' ) ),
		'state'     => $state,
		'challenge' => pa_b64url( hash( 'sha256', $verifier, true ) ),
	);
	if ( pa_shop() ) {
		$args['woo']      = '1';
		$args['currency'] = get_woocommerce_currency();
	}
	// the analytics server is another site, so wp_redirect, with it allowed for this one hop
	add_filter(
		'allowed_redirect_hosts',
		function ( $hosts ) use ( $host ) {
			$hosts[] = wp_parse_url( $host, PHP_URL_HOST );
			return $hosts;
		}
	);
	wp_safe_redirect( $host . '/connect/site?' . http_build_query( $args, '', '&', PHP_QUERY_RFC3986 ) );
	exit;
}

/* ── connect: back from the popup ─────────────────────── */

add_action( 'admin_init', 'pa_connect_return' );
function pa_connect_return() {
	// phpcs:disable WordPress.Security.NonceVerification.Recommended -- the state is the check here
	if ( ! isset( $_GET['page'], $_GET['pa_return'] ) || PA_SLUG !== $_GET['page'] ) {
		return;
	}
	if ( ! current_user_can( 'manage_options' ) ) {
		wp_die( esc_html__( 'You need to be an administrator to connect analytics.', 'platform-analytics' ), 403 );
	}
	$pending = get_transient( 'pa_connect_' . get_current_user_id() );
	delete_transient( 'pa_connect_' . get_current_user_id() );
	$state = isset( $_GET['state'] ) ? sanitize_text_field( wp_unslash( $_GET['state'] ) ) : '';
	$code  = isset( $_GET['code'] ) ? sanitize_text_field( wp_unslash( $_GET['code'] ) ) : '';
	$error = isset( $_GET['error'] ) ? sanitize_key( $_GET['error'] ) : '';
	// phpcs:enable
	$result = 'connected';
	if ( 'access_denied' === $error ) {
		$result = 'cancelled';
	} elseif ( ! is_array( $pending ) || '' === $state || ! hash_equals( $pending['state'], $state ) || '' === $code ) {
		$result = 'expired';
	} else {
		$res  = wp_remote_post(
			$pending['host'] . '/api/site-connect/token',
			array(
				'timeout' => 15,
				'headers' => array( 'Content-Type' => 'application/json' ),
				'body'    => wp_json_encode( array( 'code' => $code, 'code_verifier' => $pending['verifier'] ) ),
			)
		);
		$body = is_wp_error( $res ) ? null : json_decode( wp_remote_retrieve_body( $res ), true );
		if ( ! is_array( $body ) || 200 !== wp_remote_retrieve_response_code( $res ) || empty( $body['key'] ) || 0 !== strpos( (string) $body['key'], 'pk_' ) ) {
			$result = is_wp_error( $res ) ? 'unreachable' : 'failed';
		} else {
			// the server answers for itself, but the script must come from the address we connected to
			$script = esc_url_raw( (string) $body['script'] );
			if ( 0 !== strpos( $script, $pending['host'] . '/' ) ) {
				$script = $pending['host'] . '/s/0.1.0/w.js';
			}
			pa_save(
				array(
					'host'         => $pending['host'],
					'key'          => sanitize_text_field( $body['key'] ),
					'script'       => $script,
					'project_id'   => absint( $body['project_id'] ),
					'project_name' => sanitize_text_field( $body['project_name'] ),
					'dashboard'    => esc_url_raw( (string) $body['dashboard'] ),
				)
			);
		}
	}
	$back = pa_page_url( array( 'pa_result' => $result ) );
	// in the popup: refresh the settings tab and close; opened on its own: go to the settings page
	nocache_headers();
	?><!doctype html><html><head><meta charset="utf-8"><title><?php echo esc_html( PA_NAME ); ?></title></head><body>
<script>
(function () {
	var back = <?php echo wp_json_encode( $back ); ?>;
	try {
		if (window.opener && !window.opener.closed && window.opener.location.origin === location.origin) {
			window.opener.location.replace(back);
			window.close();
			return;
		}
	} catch (e) {}
	location.replace(back);
})();
</script>
<noscript><a href="<?php echo esc_url( $back ); ?>"><?php esc_html_e( 'Continue', 'platform-analytics' ); ?></a></noscript>
</body></html>
	<?php
	exit;
}

/* ── settings: toggles and disconnect ─────────────────── */

add_action( 'admin_post_pa_settings', 'pa_save_settings' );
function pa_save_settings() {
	if ( ! current_user_can( 'manage_options' ) ) {
		wp_die( '', 403 );
	}
	check_admin_referer( 'pa_settings' );
	$on = function ( $k ) {
		return ! empty( $_POST[ $k ] ); // phpcs:ignore WordPress.Security.NonceVerification.Missing -- checked above
	};
	pa_save(
		array(
			'outbound'    => $on( 'outbound' ),
			'downloads'   => $on( 'downloads' ),
			'forms'       => $on( 'forms' ),
			'not_found'   => $on( 'not_found' ),
			'woo'         => $on( 'woo' ),
			'skip_admins' => $on( 'skip_admins' ),
		)
	);
	wp_safe_redirect( pa_page_url( array( 'pa_result' => 'saved' ) ) );
	exit;
}

add_action( 'admin_post_pa_disconnect', 'pa_disconnect' );
function pa_disconnect() {
	if ( ! current_user_can( 'manage_options' ) ) {
		wp_die( '', 403 );
	}
	check_admin_referer( 'pa_disconnect' );
	pa_save( array( 'key' => '', 'script' => '', 'project_id' => 0, 'project_name' => '', 'dashboard' => '' ) );
	wp_safe_redirect( pa_page_url( array( 'pa_result' => 'disconnected' ) ) );
	exit;
}

/* ── the settings page ────────────────────────────────── */

add_action(
	'admin_menu',
	function () {
		add_options_page( PA_NAME, PA_NAME, 'manage_options', PA_SLUG, 'pa_render_page' );
	}
);

add_filter(
	'plugin_action_links_' . plugin_basename( __FILE__ ),
	function ( $links ) {
		array_unshift( $links, '<a href="' . esc_url( pa_page_url() ) . '">' . esc_html( pa_connected() ? __( 'Settings', 'platform-analytics' ) : __( 'Connect', 'platform-analytics' ) ) . '</a>' );
		return $links;
	}
);

add_action(
	'admin_enqueue_scripts',
	function ( $hook ) {
		if ( 'settings_page_' . PA_SLUG !== $hook ) {
			return;
		}
		wp_enqueue_style( 'pa-admin', plugins_url( 'assets/admin.css', __FILE__ ), array(), PA_VERSION );
		wp_enqueue_script( 'pa-admin', plugins_url( 'assets/admin.js', __FILE__ ), array(), PA_VERSION, array( 'strategy' => 'defer' ) );
	}
);

// a reminder on the dashboard and plugins screens until it is connected
add_action(
	'admin_notices',
	function () {
		$screen = get_current_screen();
		if ( pa_connected() || ! current_user_can( 'manage_options' ) || ! $screen || ! in_array( $screen->id, array( 'dashboard', 'plugins' ), true ) ) {
			return;
		}
		printf(
			'<div class="notice notice-info"><p>%s <a href="%s">%s</a></p></div>',
			esc_html( sprintf( /* translators: %s: product name */ __( '%s is installed. Connect it to start counting visits.', 'platform-analytics' ), PA_NAME ) ),
			esc_url( pa_page_url() ),
			esc_html__( 'Connect', 'platform-analytics' )
		);
	}
);

function pa_notice( $result ) {
	$says = array(
		'connected'    => array( 'success', __( 'Connected. Visits show up in your stats within a minute.', 'platform-analytics' ) ),
		'saved'        => array( 'success', __( 'Saved.', 'platform-analytics' ) ),
		'disconnected' => array( 'info', __( 'Disconnected. Your site no longer sends visits.', 'platform-analytics' ) ),
		'cancelled'    => array( 'info', __( 'Nothing was connected.', 'platform-analytics' ) ),
		'expired'      => array( 'error', __( 'That took too long or was opened twice. Click Connect again.', 'platform-analytics' ) ),
		'unreachable'  => array( 'error', __( 'This site could not reach your analytics address. Check it and try again.', 'platform-analytics' ) ),
		'failed'       => array( 'error', __( 'Your analytics server refused the connection. Click Connect again.', 'platform-analytics' ) ),
		'host'         => array( 'error', __( 'Type your analytics address, like https://stats.example.com.', 'platform-analytics' ) ),
	);
	if ( isset( $says[ $result ] ) ) {
		printf( '<div class="notice notice-%s is-dismissible"><p>%s</p></div>', esc_attr( $says[ $result ][0] ), esc_html( $says[ $result ][1] ) );
	}
}

function pa_toggle( $name, $label, $hint, $on ) {
	printf(
		'<label class="pa-toggle"><input type="checkbox" name="%1$s" value="1" %2$s /><span><strong>%3$s</strong><em>%4$s</em></span></label>',
		esc_attr( $name ),
		checked( $on, true, false ),
		esc_html( $label ),
		esc_html( $hint )
	);
}

function pa_render_page() {
	if ( ! current_user_can( 'manage_options' ) ) {
		return;
	}
	$s = pa_settings();
	// phpcs:ignore WordPress.Security.NonceVerification.Recommended -- display only
	$result = isset( $_GET['pa_result'] ) ? sanitize_key( $_GET['pa_result'] ) : ( isset( $_GET['pa_error'] ) ? sanitize_key( $_GET['pa_error'] ) : '' );
	echo '<div class="wrap pa-wrap"><h1>' . esc_html( PA_NAME ) . '</h1>';
	pa_notice( $result );

	if ( ! pa_connected() ) {
		?>
		<div class="pa-card">
			<h2><?php esc_html_e( 'Connect your site', 'platform-analytics' ); ?></h2>
			<p class="pa-muted"><?php esc_html_e( 'A window opens where you sign in and approve. Nothing to copy.', 'platform-analytics' ); ?></p>
			<form method="post" action="<?php echo esc_url( admin_url( 'admin-post.php' ) ); ?>" id="pa-connect">
				<input type="hidden" name="action" value="pa_connect" />
				<?php wp_nonce_field( 'pa_connect' ); ?>
				<label class="pa-field">
					<span><?php esc_html_e( 'Your analytics address', 'platform-analytics' ); ?></span>
					<input type="url" name="host" required placeholder="https://stats.example.com" value="<?php echo esc_attr( $s['host'] ); ?>" class="regular-text" />
				</label>
				<p><button type="submit" class="button button-primary button-hero"><?php esc_html_e( 'Connect', 'platform-analytics' ); ?></button></p>
			</form>
		</div>
		<?php
		echo '</div>';
		return;
	}
	?>
	<div class="pa-card">
		<div class="pa-row">
			<div>
				<h2><?php echo esc_html( $s['project_name'] ); ?></h2>
				<p class="pa-muted"><?php echo esc_html( sprintf( /* translators: %s: analytics address */ __( 'Connected to %s', 'platform-analytics' ), wp_parse_url( $s['host'], PHP_URL_HOST ) ) ); ?></p>
			</div>
			<?php if ( $s['dashboard'] ) : ?>
				<a class="button button-primary" href="<?php echo esc_url( $s['dashboard'] ); ?>" target="_blank" rel="noopener"><?php esc_html_e( 'Open your stats', 'platform-analytics' ); ?></a>
			<?php endif; ?>
		</div>
	</div>

	<form method="post" action="<?php echo esc_url( admin_url( 'admin-post.php' ) ); ?>" class="pa-card">
		<input type="hidden" name="action" value="pa_settings" />
		<?php wp_nonce_field( 'pa_settings' ); ?>
		<h2><?php esc_html_e( 'What to count', 'platform-analytics' ); ?></h2>
		<p class="pa-muted"><?php esc_html_e( 'Page views are always counted. Turn on more below.', 'platform-analytics' ); ?></p>
		<div class="pa-toggles">
			<?php
			pa_toggle( 'outbound', __( 'Outbound links', 'platform-analytics' ), __( 'Clicks on links to other sites.', 'platform-analytics' ), $s['outbound'] );
			pa_toggle( 'downloads', __( 'File downloads', 'platform-analytics' ), __( 'Clicks on PDFs, zips and other files.', 'platform-analytics' ), $s['downloads'] );
			pa_toggle( 'forms', __( 'Form submissions', 'platform-analytics' ), __( 'Which form was sent, never what was typed.', 'platform-analytics' ), $s['forms'] );
			pa_toggle( 'not_found', __( '404 pages', 'platform-analytics' ), __( 'Visits to pages that do not exist.', 'platform-analytics' ), $s['not_found'] );
			if ( pa_shop() ) {
				pa_toggle( 'woo', __( 'WooCommerce orders', 'platform-analytics' ), __( 'Each order and its total, as revenue.', 'platform-analytics' ), $s['woo'] );
			}
			pa_toggle( 'skip_admins', __( 'Ignore administrators', 'platform-analytics' ), __( 'Your own visits while signed in are not counted.', 'platform-analytics' ), $s['skip_admins'] );
			?>
		</div>
		<p><button type="submit" class="button button-primary"><?php esc_html_e( 'Save', 'platform-analytics' ); ?></button></p>
	</form>

	<form method="post" action="<?php echo esc_url( admin_url( 'admin-post.php' ) ); ?>" class="pa-disconnect">
		<input type="hidden" name="action" value="pa_disconnect" />
		<?php wp_nonce_field( 'pa_disconnect' ); ?>
		<button type="submit" class="button-link button-link-delete"><?php esc_html_e( 'Disconnect', 'platform-analytics' ); ?></button>
	</form>
	<?php
	echo '</div>';
}

/* ── on the site ──────────────────────────────────────── */

function pa_should_track() {
	if ( ! pa_connected() || is_admin() || is_customize_preview() || is_feed() || is_robots() ) {
		return false;
	}
	$s = pa_settings();
	return ! ( $s['skip_admins'] && current_user_can( 'manage_options' ) );
}

add_action(
	'wp_head',
	function () {
		if ( ! pa_should_track() ) {
			return;
		}
		$s     = pa_settings();
		$queue = 'window.platformq=window.platformq||[];';
		if ( $s['not_found'] && is_404() ) {
			$queue .= 'window.platformq.push(["capture","404",{path:location.pathname}]);';
		}
		wp_print_inline_script_tag( $queue );
		$attrs = array(
			'src'      => $s['script'],
			'defer'    => true,
			'data-key' => $s['key'],
		);
		foreach ( array( 'outbound', 'downloads', 'forms' ) as $k ) {
			if ( $s[ $k ] ) {
				$attrs[ 'data-' . $k ] = 'true';
			}
		}
		wp_print_script_tag( $attrs );
	},
	1
);

// WooCommerce: the order, once, on its thank-you page
add_action(
	'woocommerce_thankyou',
	function ( $order_id ) {
		$s = pa_settings();
		if ( ! $s['woo'] || ! pa_should_track() || ! function_exists( 'wc_get_order' ) ) {
			return;
		}
		$order = wc_get_order( $order_id );
		if ( ! $order || $order->get_meta( '_pa_counted' ) ) {
			return;
		}
		$order->update_meta_data( '_pa_counted', '1' );
		$order->save();
		$props = array(
			'revenue'  => (float) $order->get_total(),
			'currency' => $order->get_currency(),
			'order_id' => (string) $order->get_order_number(),
			'items'    => (int) $order->get_item_count(),
		);
		wp_print_inline_script_tag( 'window.platformq=window.platformq||[];window.platformq.push(["capture","purchase",' . wp_json_encode( $props ) . ']);' );
	}
);
