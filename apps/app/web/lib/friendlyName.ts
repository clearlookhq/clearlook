/* A made-up, friendly name for someone who hasn't signed in ("Quick Egret"), so a list of anonymous
 * visitors reads as people, not ids. The same id always gets the same name; it's only a label, never
 * stored, and two people can share one. */

const ADJ = ['Quick', 'Calm', 'Bright', 'Gentle', 'Bold', 'Swift', 'Quiet', 'Lucky', 'Brave', 'Clever', 'Merry', 'Sunny', 'Witty', 'Keen', 'Noble', 'Jolly', 'Proud', 'Eager', 'Fair', 'Glad', 'Kind', 'Lively', 'Mellow', 'Nimble', 'Plucky', 'Rapid', 'Steady', 'Tidy', 'Vivid', 'Warm', 'Zesty', 'Cosy']
const ANIMAL = ['Egret', 'Otter', 'Falcon', 'Badger', 'Heron', 'Lynx', 'Panda', 'Robin', 'Fox', 'Koala', 'Gecko', 'Ibis', 'Marten', 'Puffin', 'Raven', 'Seal', 'Tapir', 'Wren', 'Yak', 'Zebra', 'Bison', 'Crane', 'Dingo', 'Finch', 'Hare', 'Jay', 'Lemur', 'Moose', 'Newt', 'Owl', 'Quail', 'Stork']

export function friendlyName(id: string): string {
  // FNV-1a over the id: spread out, stable everywhere
  let h = 0x811c9dc5
  for (let i = 0; i < id.length; i++) {
    h ^= id.charCodeAt(i)
    h = Math.imul(h, 0x01000193) >>> 0
  }
  return `${ADJ[h % ADJ.length]} ${ANIMAL[(h >>> 8) % ANIMAL.length]}`
}
