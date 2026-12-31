---
title: Referrals with FirstPromoter
nav: Referrals and FirstPromoter
description: Pay invite rewards through FirstPromoter. Your server turns Clearlook's referral.qualified webhook into a FirstPromoter signup.
icon: gift
order: 25.77
---

# Referrals with FirstPromoter

Clearlook finds out who invited whom. FirstPromoter pays the reward. Your server joins the two: Clearlook never holds your FirstPromoter key.

## Once per person who invites

Make them a promoter in FirstPromoter, and keep their referral token next to your user:

```bash
curl -X POST https://api.firstpromoter.com/api/v2/company/promoters \
  -H "Authorization: Bearer $FIRSTPROMOTER_API_KEY" \
  -H "Account-ID: $FIRSTPROMOTER_ACCOUNT_ID" \
  -H "Content-Type: application/json" \
  -d '{"email": "ada@example.com", "cust_id": "u_ada"}'
```

The token is in `promoter_campaigns[].ref_token` of the answer.

## On each referral.qualified

[Check the signature](/app-links/webhooks), look up the referrer's token by `referrer_user_id`, and record the signup:

```ts
await fetch('https://api.firstpromoter.com/api/v2/track/signup', {
  method: 'POST',
  headers: {
    Authorization: `Bearer ${process.env.FIRSTPROMOTER_API_KEY}`,
    'Account-ID': process.env.FIRSTPROMOTER_ACCOUNT_ID!,
    'Content-Type': 'application/json',
  },
  body: JSON.stringify({ ref_id: referrer.firstpromoterToken, uid: data.invitee_user_id }),
})
```

`uid` is your own id for the new person, so FirstPromoter can match their later payments. Then mark it in Clearlook so the Invites list stays true:

```bash
curl -X PATCH https://app.clearlook.dev/api/v1/referrals/$REFERRAL_ID \
  -H "Authorization: Bearer $CLEARLOOK_API_KEY" \
  -H "Content-Type: application/json" -d '{"reward_status": "rewarded"}'
```

Check the current fields in FirstPromoter's API reference before you ship: their names are theirs to change.
