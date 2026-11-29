/* Development only: give the throwaway test owner a fresh password, saved to
 * .data/test-owner.txt (git-ignored), and clear the sign-in lock. */
import { randomBytes } from 'node:crypto'
import { writeFileSync } from 'node:fs'
import { postgres } from '../src/server/db.ts'
import { hashPassword } from '../src/server/auth.ts'

const pw = randomBytes(12).toString('hex')
await postgres().query(`UPDATE users SET password_hash = $1 WHERE email = 'owner@example.test'`, [await hashPassword(pw)])
await postgres().query(`DELETE FROM login_attempts WHERE email = 'owner@example.test'`)
writeFileSync('.data/test-owner.txt', `owner@example.test\n${pw}\n`)
console.log('test owner reset; credentials in .data/test-owner.txt')
process.exit(0)
