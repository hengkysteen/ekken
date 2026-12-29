type Point = { x: number; y: number }
type Card = Point & { width: number; height: number }

const HORIZONTAL_CLEARANCE = 16
const VERTICAL_CLEARANCE = 36

export function findLoopbackLane(source: Point, target: Point, cards: readonly Card[]): number {
  const leftX = Math.min(source.x, target.x)
  const rightX = Math.max(source.x, target.x)
  const obstacles = cards
    .map(({ x, y, width, height }) => ({
      left: x - HORIZONTAL_CLEARANCE,
      right: x + width + HORIZONTAL_CLEARANCE,
      top: y - VERTICAL_CLEARANCE,
      bottom: y + height + VERTICAL_CLEARANCE
    }))
    .filter(card => card.right > leftX && card.left < rightX)

  const midpoint = (source.y + target.y) / 2
  const below = obstacles.reduce(
    (y, card) => Math.max(y, card.bottom),
    Math.max(source.y, target.y) + VERTICAL_CLEARANCE
  )
  const candidates = [midpoint, below]
  let minLaneY = -Infinity
  let maxLaneY = Infinity

  for (const card of obstacles) {
    candidates.push(card.top, card.bottom)

    for (const end of [source, target]) {
      if (end.x <= card.left || end.x >= card.right) continue
      // Vertical legs stay beside the handles and stop before crossing a card.
      if (end.y <= card.top) maxLaneY = Math.min(maxLaneY, card.top)
      else if (end.y >= card.bottom) minLaneY = Math.max(minLaneY, card.bottom)
      else return below
    }
  }

  return candidates
    .filter(y => y >= minLaneY && y <= maxLaneY)
    // Both vertical legs together are shortest when the lane is nearest the midpoint.
    .sort((a, b) => Math.abs(a - midpoint) - Math.abs(b - midpoint))
    .find(y => obstacles.every(card => y <= card.top || y >= card.bottom)) ?? below
}
