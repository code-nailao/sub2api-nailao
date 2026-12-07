// A cross-origin iframe keeps its WindowProxy across navigations. The page's
// protocol defines when it starts a new delivery; captured work must not
// publish into a later one, even when its target window still compares equal.
export function frameRounds() {
  let round = 0;
  let revision = 0;
  return {
    restart() { round++; },
    connectionChanged() { revision++; },
    capture() {
      const started = round, connection = revision;
      return () => round === started && revision === connection;
    },
  };
}
