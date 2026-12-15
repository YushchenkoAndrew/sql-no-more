//go:build !race

package components

// raceDetector is true when the tests run with -race, which makes the runtime
// allocate more for the same work: the limits on counts are for the other run.
const raceDetector = false
