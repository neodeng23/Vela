import 'dart:async';

/// Broadcast wake signal for TaskDock: emitted whenever a UI action starts a
/// new background job, so the dock can refresh immediately instead of waiting
/// for its idle poll interval.
final StreamController<void> jobsWake = StreamController<void>.broadcast();
