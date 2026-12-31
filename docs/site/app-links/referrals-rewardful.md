---
title: Referrals with Rewardful
nav: Referrals and Rewardful
description: Pay invite rewards through Rewardful. Each person who invites becomes an affiliate; Clearlook's webhook tells your server who brought whom.
icon: gift
order: 25.78
---

# Referrals with Rewardful

Rewardful pays commissions on payments it tracks, mostly through Stripe. Clearlook tells your server who invited whom; your server ties that to Rewardful. Clearlook never holds your Rewardful secret.

## Once per person who invites

Make them an affiliate. Rewardful's API takes your API secret as the Basic auth user name, with an empty password, and form fields:

```bash
curl https://api.getrewardful.com/v1/affiliates \
  -u "$REWARDFUL_API_SECRET:" \
  -d first_name=Ada -d last_name=Lovelace -d email=ada@example.com
```

Keep the affiliate id next to your user.

## On each referral.qualified

[Check the signature](/app-links/webhooks), then store the affiliate of `referrer_user_id` on the new person (`invitee_user_id`). When that person pays, attach the referral to their Stripe customer the way Rewardful's custom Stripe guide describes, so the commission goes to the right affiliate.

Rewardful's API has no call to make a referral directly, so the payment is what ties the two together. If your reward is not tied to a payment (a free month, credits), you don't need Rewardful: give it from your own server on `referral.qualified`, then mark it rewarded:

```bash
curl -X PATCH https://app.clearlook.dev/api/v1/referrals/$REFERRAL_ID \
  -H "Authorization: Bearer $CLEARLOOK_API_KEY" \
  -H "Content-Type: application/json" -d '{"reward_status": "rewarded"}'
```

Check Rewardful's developer docs for the current fields before you ship.
