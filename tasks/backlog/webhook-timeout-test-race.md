# A race in TestWebhookTimesOut

`internal/server`'s `TestWebhookTimesOut` fails now and then on a loaded machine: "the App has 1m0s to answer", then a 408 from `POST /_twin/webhooks/wait`.

`newWallTwin` puts every timer the twin asks for on one channel: the delivery's 10 seconds and the wait's own timeout. The App's handler takes the first one off it and fires it. If the wait asks before the delivery does, the handler fires the wait's timer, and the delivery's is never fired. The handler should pass over a timer that isn't of 10 seconds, or the fixture keep the two apart. Seen once, while building card 290, with three other cards' checks running; 15 runs of it alone passed.
