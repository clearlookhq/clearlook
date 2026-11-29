# Common causes, roughly in order of how often they happen

1. **Tracking broke.** The script was removed in a deploy, a consent banner started blocking it, or a content security policy blocks it. Every slice drops at once, often to near zero.
2. **A campaign ended or a source changed.** Paid, email or social traffic stops; the drop sits in one channel or utm_campaign.
3. **A release broke something.** Errors spike on one page soon after a deploy; one browser or device often carries it; the funnel loses people at one step.
4. **A third party is down.** Payments, sign-in or a CDN; errors name the outside host; uptime monitors may show it.
5. **Bots.** A spike in visitors with no conversions, one country or one network, very short visits. Clearlook already leaves known bots out; new ones can slip through.
6. **A pricing or content change.** Conversion moves without any error, on the changed page only.
7. **The calendar.** A holiday, a weekend, a newsletter day last week. Check the same weekday further back.
