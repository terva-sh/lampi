package recall

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"time"

	"modernc.org/sqlite"
)

// The SQLite driver interrupts a query when its context ends only while
// the query takes its first step. A later rows.Next can walk a long way
// past the deadline: for a search, every row the index matches until
// the next one passes the other conditions. scanDeadlineFunc is a guard
// the search query evaluates on each row the index yields, which fails
// the scan once the request's deadline passes.
const scanDeadlineFunc = "lampi_before"

// scanDeadlineMarker is the guard's error text. It reaches Go inside
// the driver's error string, so it is matched as text.
const scanDeadlineMarker = "lampi: scan passed its read deadline"

// scanEpoch is the monotonic origin of the guard's deadlines, so a step
// of the wall clock neither trips a fast scan nor frees a slow one.
var scanEpoch = time.Now()

func init() {
	// Not deterministic, and given d.id, so SQLite evaluates it on every
	// row rather than once. It costs about 0.13 µs a row: 12 ms on a scan
	// of 100,000 rows, measured on a workstation.
	sqlite.MustRegisterScalarFunction(scanDeadlineFunc, 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if ns, ok := args[0].(int64); ok && int64(time.Since(scanEpoch)) >= ns {
			return nil, errors.New(scanDeadlineMarker)
		}
		return int64(1), nil
	})
}

// scanDeadline is ctx's deadline for the guard, as nanoseconds since
// scanEpoch on the monotonic clock, or 0 when ctx has none, which
// leaves the guard out. A deadline already at or before the epoch is 1,
// so it still trips.
func scanDeadline(ctx context.Context) int64 {
	if d, ok := ctx.Deadline(); ok {
		return max(int64(d.Sub(scanEpoch)), 1)
	}
	return 0
}

// scanErr turns the guard's failure into context.DeadlineExceeded,
// keeping the driver's error for the log.
func scanErr(err error) error {
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && strings.Contains(err.Error(), scanDeadlineMarker) {
		return fmt.Errorf("%w: %w", context.DeadlineExceeded, err)
	}
	return err
}
