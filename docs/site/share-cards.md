---
title: Share cards
description: Turn your real numbers into a picture to post, with a link where anyone can check it.
icon: image
order: 23
---

# Share cards

A share card is a picture of one of your numbers, ready for WhatsApp, Instagram, X or LinkedIn. Open **Web**, press **Share**, then **Make a picture to post**. Owners and admins can make them.

## The cards

| Card | What it shows |
|---|---|
| Weekly recap | One number for 7 days, a bar for each day, and two more numbers |
| Milestone | The last round number you passed, and how long it took |
| One number | Any number or goal, as big as it goes |
| Growth | A month, quarter or year against the one before |
| Revenue | How sales moved and where they came from |
| Customers | Visitors, taps and goals together |
| Launch day | One day you name, its number and where most people came from |
| First sale | The day of the first sale Clearlook knows of. What it was worth stays hidden until you show it |
| Uptime | How much of the month, quarter or year your site was up, and how long since it was last down |
| App | Installs or crash-free sessions, on a phone |
| Year in review | Your year as a set of pictures to swipe through |

A card is only offered when there is something to put on it. First sale needs a sale, Uptime needs a check that has run for 7 days, App needs the mobile SDK.

Each comes in four sizes (portrait, story, square, wide), light or dark, in English, French, Portuguese, Spanish or Arabic.

## A set to swipe through

**Year in review** is always a set: a cover, your visitors, the busiest month, the best day, countries, where people came from, top pages, visits from AI assistants, and a thank you. A picture is left out when there is nothing to say on it.

Weekly recap, One number, Growth, Customers and Launch day can be a set too. Switch **Pictures** to **Several**.

- Pick a picture to see it large. The cross takes it out, the plus puts it back.
- Countries, sources and pages show their names under the picture. Tap a name to leave it out. What you leave out isn't stored with the card.
- Page addresses that look private (an email, a long number, a code) are never offered.

When it's made, **Share** sends every picture at once from a phone. **All pictures** downloads them together. **PDF for LinkedIn** is the file LinkedIn wants: add it to a post as a document and it becomes a carousel.

## Make it yours

Five styles, each drawn live with your own numbers while you choose:

| Style | What it is |
|---|---|
| Number | Your number built in 3D, standing on a full colour ground |
| Chart | Your days as a row of blocks, the best one in gold |
| Scene | Drawn objects that match the card: notes and coins for revenue, a winner's cup for a milestone |
| Poster | A picture cut to a shape, with your number on a plate. Each colour has its own picture, or use your photo |
| Photo | Big words on a picture that fills the card. Each colour has its own, or use your photo |

Pick one of eight colours, or press **+** for your brand's own. Clearlook works out every other colour from it and keeps all words easy to read, whatever you pick. Your style and colour are remembered for the next card.

A photo you add is made smaller and saved again, so the place and phone stored inside it are dropped. It is deleted when you remove its card.

## How much of a number shows

- **Exact**: 1,284
- **Rounded**: 1,000+. Always rounded down.
- **Hidden**: only how it changed, or the shares. The chart has no numbers.

Revenue starts hidden. To show an amount you say yes once more, every time.

## The numbers are the dashboard's

A card shows what the dashboard shows for the same days, in your site's time zone, without bots. Some rules keep it fair:

- Uptime is rounded down, so 99.998% says 99.99%. Only a period without any outage says 100%.
- The change is left out when the days before had fewer than 30, or weren't all counted.
- A week or month that is still running says so, and is compared with the same part of the one before.
- If counting began part way through, the card starts on that day and says it.
- A fall is shown in a quiet colour, never red.
- No card shows a visitor, an email, a city, a customer or a private page address.

## Round numbers

Each night Clearlook looks at your totals: visitors, goals, sales, countries and visits from AI assistants. When you pass a round number (100, 500, 1,000 and up, or your first sale), the **Web** page says so for 7 days, with a button that makes the card. Each is announced once.

The weekly email has a **Share this week** button too. It never has an amount of money in it.

## Ask your AI app

A connected AI app can call `list_milestones` and `create_share_card`. It tells you what the card will show and waits for your yes. The card says which app made it. Amounts of money can only be put on a card by you, in the dashboard. See [AI tools](/ai/tools).

## Anyone can check it

Each card has a code and a page, like `clearlook.dev/v/7KX2QM8HP`. The page shows the card, its days and what the number counts. The numbers are frozen when the card is made. To change anything, make a new card.

Turn **Link to check it** off and the card has no page, and doesn't say Verified.

Cards from a Clearlook you host yourself say **Made with Clearlook**, and their pages are on your own server. Only clearlook.dev can vouch for its own numbers.

## Taking one back

**Settings › Shared cards** lists every card with how often its page was opened. **Remove** turns off its page and picture at once. Copies that people or apps already saved may stay up. The switch there turns share cards off for the whole site.
