# Reviews while a team is asked

> A team asked to review blocks every review of that pull request through the API, and since card 178 a CODEOWNERS file asks teams by itself.

`reviewwrite.TeamAsked` answers "not implemented" to a review submitted, a review comment and a reply, over both APIs, while any team is asked: whether a review ends the team's request isn't modelled. `requestReviews` without `union` is refused then too. So a reviewer App can't review a pull request that a team owns files of, which is a common setup.

GitHub's docs or a capture may settle it: does a member's review end the team's request, and does an App's or an outsider's leave it alone? If only a member's can end it, everyone else's could be served now.
