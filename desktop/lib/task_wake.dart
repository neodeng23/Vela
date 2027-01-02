import 'dart:async';

import 'package:flutter/foundation.dart';

/// Broadcast wake signal for TaskDock: emitted whenever a UI action starts a
/// new background job, so the dock can refresh immediately instead of waiting
/// for its idle poll interval.
final StreamController<void> jobsWake = StreamController<void>.broadcast();

/// Whether the floating TaskDock (bottom-right) is currently on screen.
/// Pages with their own bottom-right floating button (内容页「回到顶部」) read
/// this to lift the button above the dock instead of overlapping it.
final ValueNotifier<bool> taskDockVisible = ValueNotifier<bool>(false);
