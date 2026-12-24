# Account time zones

Since card 274 the few times REST renders in local time (an organisation invitation's `created_at` and the others in [its doc](../../docs/rest-organisation.md)) are in the zone of the account reading them, from its `user_created`'s `time_zone`, and in UTC without one. Left:

- **Whose zone it is** is believed: every capture's reader was also the inviter. The invitations list read by a second owner whose time zone differs settles it, as does a webhook of a rule changed by each.
- **The `Time-Zone` request header** isn't read. GitHub's REST docs give an order for a commit's date (a date with an offset, the header, the user's last known zone, then UTC; from memory, to be read again); they don't say it reaches these fields.
- **A zone that changes**: GitHub takes it from the browser a user last signed in with, so an event would set it again. Only `user_created` does.
