// Package hidden holds one test: that nothing private is shown through what is
// public (docs/server.md#apps, card 349). Its world links public and private things
// in every way the twin has, and marks each private one with a word of its own. Apps
// that hold one permission each ask everything the twin serves, over REST, GraphQL
// and their webhooks, and the whole of each answer is searched for the words.
package hidden
