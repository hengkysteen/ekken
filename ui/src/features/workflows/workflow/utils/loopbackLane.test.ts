import { describe, expect, it } from 'vitest'
import { findLoopbackLane } from './loopbackLane'

describe('findLoopbackLane', () => {
  const source = { x: 832, y: 90 }
  const target = { x: 68, y: 490 }
  const cards = [
    { x: 600, y: 0, width: 200, height: 180 },
    { x: 100, y: 400, width: 200, height: 180 }
  ]

  it('routes between rows when there is room', () => {
    expect(findLoopbackLane(source, target, cards)).toBe(290)
  })

  it('routes above the cards when the bottom detour is longer', () => {
    const targetInSameRow = { ...target, y: 70 }
    const sameRow = [cards[0], { ...cards[1], y: 0 }]

    expect(findLoopbackLane(source, targetInSameRow, sameRow)).toBe(-36)
  })

  it('skips a clear horizontal lane when a vertical leg would cross a card', () => {
    const lowerTarget = { ...target, y: 690 }
    const lowerCards = [cards[0], { ...cards[1], y: 600 }]
    const blockingCard = { x: 810, y: 200, width: 200, height: 80 }

    expect(findLoopbackLane(source, lowerTarget, lowerCards)).toBe(390)
    expect(findLoopbackLane(source, lowerTarget, [...lowerCards, blockingCard])).toBe(-36)
  })
})
