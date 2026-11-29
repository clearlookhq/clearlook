# Add to Slack

Alerts can reach a Slack channel in one click ("Add to Slack") once this server has its own Slack app.
Without one, people paste an incoming webhook address instead, which still works.

## Make the app (about two minutes)

1. Open https://api.slack.com/apps, choose **Create New App**, then **From a manifest**, and pick your workspace.
2. Paste this, with your server's address in place of `https://stats.example.com`:

```yaml
display_information:
  name: Analytics alerts
  description: Uptime, error and traffic alerts from your analytics server
oauth_config:
  redirect_urls:
    - https://stats.example.com/api/slack/callback
  scopes:
    bot:
      - incoming-webhook
settings:
  org_deploy_enabled: false
  socket_mode_enabled: false
  token_rotation_enabled: false
```

3. Under **Basic Information**, copy the **Client ID** and **Client Secret**.
4. Start the server with them:

```sh
SLACK_CLIENT_ID=... SLACK_CLIENT_SECRET=... platform serve
```

To let other Slack workspaces add it too, turn on **Manage Distribution** in the app's settings.
