---
title: Referrals
nav: Referrals
description: Invite links that credit the person who shared them. Three calls in the app, a webhook to your server, and a list of who brought the most people.
icon: gift
order: 25.75
---

# Referrals

A person in your app shares an invite link. A friend taps it, installs the app and signs up. Clearlook records who invited whom, counts it once, and tells your server so you can give the reward.

It works on Android, iPhone, Flutter and React Native, with the same three calls everywhere.

## 1. Say who is signed in

After sign up or log in, pass your app's own user id. Never an email address or phone number: Clearlook refuses those.

```dart
await Clearlook.setUserId(user.id);
```

```kotlin
Clearlook.setUserId(user.id)
```

```swift
Clearlook.setUserId(user.id)
```

```ts
Clearlook.setUserId(user.id)
```

`setUserId` also links analytics to that person, the same as `identify`, hashed on the phone.

## 2. Make an invite link

```dart
final url = await ClearlookLinks.instance.createInviteLink(domain: 'go.yourapp.com', link: 'https://yourapp.com/invite');
if (url != null) Share.share('Join me on Your App: $url');
```

```kotlin
ClearlookLinks.createInviteLink(LinkParams(domain = "go.yourapp.com", link = "https://yourapp.com/invite")) { url ->
    if (url != null) share(url)
}
```

```swift
ClearlookLinks.shared.createInviteLink(LinkParams(domain: "go.yourapp.com", link: "https://yourapp.com/invite")) { url in
    if let url { share(url) }
}
```

```ts
const url = await ClearlookLinks.createInviteLink({ domain: 'go.yourapp.com', link: 'https://yourapp.com/invite' })
```

The same person and page always get the same link, so it is safe to call each time the share sheet opens. The link holds no user id: it is a short code like `go.yourapp.com/~r4k2m9x1qa`.

It answers `null` when nobody is signed in yet or the server can't be reached. Don't share a plain link in that case, or the invite won't be credited.

## 3. Count it

When the friend does the thing you reward, call:

```dart
await ClearlookLinks.instance.qualifyReferral(); // "signup"
```

```kotlin
ClearlookLinks.qualifyReferral() // or qualifyReferral("first_order")
```

```swift
ClearlookLinks.shared.qualifyReferral()
```

```ts
ClearlookLinks.qualifyReferral()
```

The friend's phone remembers the invite from the moment the link opens the app, including after an install. When `setUserId` runs, the referral is recorded. `qualifyReferral` counts it, once. Offline calls are kept and sent later.

## Rewards worth money

A phone can be changed by its owner, so for rewards worth money confirm from your server with a project key (Settings, Keys):

```bash
curl -X POST https://app.clearlook.dev/api/v1/referrals/qualify \
  -H "Authorization: Bearer $CLEARLOOK_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"user_id": "u_bo", "event": "first_order"}'
```

The answer says who invited them. `404 not_referred` means nobody did. A referral confirmed this way shows "confirmed by your server" and its webhook says `"source": "server"`.

## The rules

- One referral per person who joins. The first invite they opened wins.
- Nobody can invite themselves (`409 self_referral`).
- One tap credits one account. A second account made from the same tap gets `409 click_used`.
- Only links made with `createInviteLink` count. Ordinary links never credit anyone.
- Clearlook never matches people by IP address or device. The link that opened the app is the only proof.

## Webhook

Add a webhook for `referral.qualified` in Links, Apps, Webhooks, or with the API. See [Link webhooks](/app-links/webhooks). The payload:

```json
{
  "type": "referral.qualified",
  "data": {
    "referral_id": "ref_…",
    "referrer_user_id": "u_ada",
    "invitee_user_id": "u_bo",
    "event": "signup",
    "source": "app",
    "link_id": "lnk_…",
    "joined_at": "2026-12-16T09:00:00Z",
    "qualified_at": "2026-12-16T09:02:10Z"
  }
}
```

## See who brought the most

Links, Apps, Invites shows four counts (invite links, joined, counted, rewarded), the people who brought the most, and the rewards still to give, each with Mark rewarded and Reject. The same list is at `GET /api/v1/referrals`, and agents can read it with the `get_referrals` tool.

## Paying rewards through a program

- [FirstPromoter](/app-links/referrals-firstpromoter)
- [Rewardful](/app-links/referrals-rewardful)

## Try it on two phones

1. Phone A: sign in, open your share screen, share the invite link.
2. Phone B, without the app: tap the link, install, open, sign up.
3. Links, Apps, Invites shows A with one counted, and your webhook receives `referral.qualified` with A as the referrer.
