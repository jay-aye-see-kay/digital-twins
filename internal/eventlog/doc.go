// Package eventlog is the envelope of a write: who does what, and when. The name is from
// when writes were kept in a log.
//
// A write's content is a Payload, a struct of the domain that knows it, and says a cause
// ("comment posted"), never an effect. What refuses it and what it does are its module's
// (internal/projection), and its number and its time the engine's (internal/engine).
package eventlog
