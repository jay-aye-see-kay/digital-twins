# More that can go wrong with a delivery

> Left out of card 190 ([faults and disorder](../../docs/webhooks.md#faults-and-disorder)), as no test has needed it yet.

- **Two effects on one delivery**, above all a duplicate that comes late: only the oldest rule fires, so a duplicate always comes right after. A redelivery by the harness, without the App asking, would do it too.
- **An answer cut off by a crash**: the App gets the delivery and hangs up. The consumer has to do that itself today ([W20](../../docs/webhooks.md#open-questions)).
- **An unknown `action` in a rule** matches nothing and isn't refused, as the twin has no list of actions outside its tests (`webhooktest/events.txt`).
