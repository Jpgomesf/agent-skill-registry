package registry

import "time"

// Metrics is the domain-metric seam. The default is nopMetrics; the Prometheus
// implementation in internal/observability structurally satisfies it and is
// injected via Deps.Metrics at boot.
type Metrics interface {
	ObservePublish(result string, dur time.Duration) // success|conflict|invalid|error
	IncResolve(result string)                        // hit|no_match|pack_not_found
	IncDownload(result string)                       // redirect|not_found|yanked
	IncValidationFailure(reason string)              // skillpack reason tokens
	IncDedupHit()
	ObserveS3(op string, dur time.Duration) // put|head|presign
}

// nopMetrics is the zero-cost default used when Deps.Metrics is nil.
type nopMetrics struct{}

func (nopMetrics) ObservePublish(string, time.Duration) {}
func (nopMetrics) IncResolve(string)                    {}
func (nopMetrics) IncDownload(string)                   {}
func (nopMetrics) IncValidationFailure(string)          {}
func (nopMetrics) IncDedupHit()                         {}
func (nopMetrics) ObserveS3(string, time.Duration)      {}

// Compile-time proof nopMetrics satisfies Metrics.
var _ Metrics = nopMetrics{}
