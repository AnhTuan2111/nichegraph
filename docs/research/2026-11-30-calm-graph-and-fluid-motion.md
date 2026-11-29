# A calm graph and fluid motion

Date: 30 November 2026. The owner, on 29 November 2026: the graph "trôi nổi lềnh bềnh quá, cảm giác ko ổn định" (floats
about too much, feels unstable), and the app is not yet as smooth as using an iPhone; study how the iPhone does it and
apply it. This note records why the graph moves as it does today and what Apple and two graph libraries say about
motion.

## Why the graph floats today

Read in the code on `main` at 2026-11-30 and in the libraries it uses (`web/node_modules`).

- **Every new piece of data restarts the whole layout.** `three-forcegraph` 1.43.6, which `3d-force-graph` draws with,
  runs `state.d3ForceLayout.stop().alpha(1)` ("re-heat the simulation") whenever `graphData` changes
  (`dist/three-forcegraph.mjs:1108`). In d3-force, *alpha* "is roughly analogous to temperature in simulated
  annealing"; 1 is its hottest (`d3-force-3d` README). `web/src/graph/graph-view.tsx` calls `fg.graphData` each time the
  graph changes: a Run storing a batch, a node clicked (its Claims are added to the data), the "Ý kiến" chip. So one
  click on a node sets every node in the graph moving again, not only the new Claims.
- **The layout runs in view.** `warmupTicks` defaults to 0 (`three-forcegraph.mjs:394`, "how many times to tick the
  force engine at init before starting to render"), so the first graph is drawn while it is still settling.
- **It stops by the clock, not when it is still.** `graph-view.tsx` sets `cooldownTime(3500)`; d3's default alpha
  decay "corresponds to 300 iterations" (`d3-force-3d` README), about five seconds at 60 frames a second, so the layout
  is cut off while nodes still move.
- **Friction is d3's default.** `d3VelocityDecay` is 0.4 (`three-forcegraph.mjs:376`); the README calls it "akin to
  atmospheric friction" and says less of it "risks numerical instabilities and oscillation".
- **The camera eases on a fixed curve, and turns before it moves.** `cameraPosition` with a duration tweens the
  position over the whole duration and the point looked at over a third of it, both `Easing.Quadratic.Out`
  (`three-render-objects/dist/three-render-objects.mjs:243-249`). A new `cameraPosition` cancels the running tweens
  and starts again from rest (`_cancelCameraTweens`, line 233). `graph-view.tsx` flies 1,200 ms to a selected node and
  900 ms to the first frame.
- **Turning the view stops dead.** The orbit controls are three.js `OrbitControls` (line 498) and nothing sets
  `enableDamping`, so a drag that ends with the mouse still moving stops at once.

## Apple

- **Springs, described by duration and bounce.** WWDC23 "Animate with springs"
  ([10158](https://developer.apple.com/videos/play/wwdc2023/10158/)): a spring "uses just 2 parameters: duration and
  bounce"; springs are the default animation in SwiftUI; "When you're not sure, use a spring with bounce 0, which is
  also what you get if you don't specify the bounce". Bounce 0 gives "this smooth curve" with no overshoot; "a small
  bounce, like around 15%, doesn't feel very bouncy yet"; be "cautious about using values higher than around 0.4". The
  conversion, as Flutter's `SpringDescription.withDurationAndBounce` documents it after SwiftUI: mass 1, stiffness
  (2π ÷ duration)², damping 4π × (1 − bounce) ÷ duration for bounce ≥ 0, so bounce 0 is critical damping 4π ÷ duration
  ([Flutter](https://api.flutter.dev/flutter/physics/SpringDescription/SpringDescription.withDurationAndBounce.html);
  corrected after CodeRabbit on #28, the first reading of the talk's slide was wrong). The talk's examples use
  `.spring(duration: 0.5)` and `.snappy(duration: 0.4)`.
- **Why springs and not curves: interruption keeps velocity.** Same talk: an ease curve "is just a prespecified curve,
  so there's no way to represent an initial velocity"; "a spring animation uses the velocity it had when it was
  retargeted as the initial velocity towards its new destination"; the duration "is a perceptual duration", and "you
  shouldn't wait for the settling duration for user-facing changes".
- **Fluid interfaces.** WWDC18 "Designing Fluid Interfaces"
  ([803](https://developer.apple.com/videos/play/wwdc2018/803/)): "Everything needs to respond instantly"; "a fully
  redirectable interface"; "maintain spatial consistency throughout movement"; "The line is completely unbroken, and
  there are no sudden changes in direction"; for elastic behaviour Apple likes "to avoid using duration" and speaks of
  "damping ratio and frequency response", damping from "100% ... no overshoot" to "0% ... oscillate indefinitely". A
  summary of the rest of the talk (not checked against the transcript) adds 1:1 tracking during a gesture and
  projecting momentum when it ends.
- The Human Interface Guidelines' Motion page could not be read: it is drawn by JavaScript and the fetch returned only
  its title.

## Graph libraries

- **vis-network stabilises before it shows the graph.** Its physics options
  ([docs](https://visjs.github.io/vis-network/docs/network/physics.html)): `stabilization` is on by default, up to
  1,000 iterations "on load", then `fit` "zoom[s] to fit all nodes when the stabilization is finished"; the simulation
  stops "once the minimum velocity is reached for all nodes" (`minVelocity` 0.1); `maxVelocity` 50 limits how fast a
  node moves. `stopSimulation()` stops the physics; dragging a node or changing the data starts it again, and `setData`
  stabilises again ([network](https://visjs.github.io/vis-network/docs/network/)).
- **d3-force can hold nodes in place.** A node with `fx`, `fy`, `fz` set has its position reset to them and its
  velocity set to zero after every tick (`d3-force-3d` README); `graph-view.tsx` already pins the selected entity this
  way. A held node still pushes and pulls the others.
- **three-forcegraph can settle the layout before drawing it**, with `warmupTicks`: each time the data changes it ticks
  the simulation that many times before it draws again (`three-forcegraph.mjs:1159`, inside the block that runs on a
  change of `graphData`).
