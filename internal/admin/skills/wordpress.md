---
name: clearlook-wordpress
description: Clearlook on a WordPress site.
---

# Clearlook on WordPress

- **Plugin:** {{BASE}}/downloads/wordpress.zip, installed from Plugins › Add New › Upload, then the write key pasted in Settings › Clearlook. It adds the tag to every page and skips signed-in admins.
- **Without the plugin:** a header-scripts plugin, or the theme's `header.php` before `</head>` (a child theme, so updates keep it).
- **Caching plugins** (WP Rocket, LiteSpeed) sometimes delay or combine scripts: `w.js` is excluded from delay and combine.
- **WooCommerce:** an order event goes on the thank-you page: `clearlook.capture('Order completed', { revenue: 49.0, currency: 'EUR' })`.
