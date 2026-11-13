// Lightweight cross-component counters for the performance HUD. Kept outside
// Vue's reactivity on purpose: at a few thousand messages per second every
// reactive property write would cost more than the counter itself.
export const metrics = {
  received: 0,
  dropped: 0,
};

export function bumpReceived(n) {
  metrics.received += n || 1;
}

export function bumpDropped(n) {
  metrics.dropped += n || 1;
}

export function snapshot() {
  return { received: metrics.received, dropped: metrics.dropped };
}
