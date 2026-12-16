package zapret

import "github.com/zapretmanager/zmwin/internal/osx"

// Restart paths must not report a successful pause unless the supervisor
// confirmed the process stopped. The seam permits deterministic error tests.
var stopRestartProcess = osx.ProcStopChecked
