package topology

import "log/slog"

func quietLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }
