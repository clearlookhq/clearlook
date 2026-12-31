/**
 * In a browser (ionic serve, a PWA) there is no app to open, so links are not resolved here: every
 * call answers politely and nothing is sent. Use Clearlook's web analytics for the web build.
 */
import { WebPlugin } from '@capacitor/core'
import type { ClearlookNativePlugin } from './definitions'

export const WEB_MESSAGE =
  "App links work in the Android and iOS builds, not in a browser. Run the app on a phone or emulator (npx cap run android, npx cap run ios) to try them."

export class ClearlookWeb extends WebPlugin implements ClearlookNativePlugin {
  async start() {}
  async track() {}
  async screen() {}
  async assistantOpen() {}
  async identify() {}
  async setUserId() {}
  async reset() {}
  async setConsent() {}
  async optOut() {}
  async optIn() {}
  async isOptedOut() {
    return { value: false }
  }
  async addBreadcrumb() {}
  async flush() {}
  async contact() {}
  async captureError() {}
  async testCrash() {}
  async getInitialLink() {
    return {}
  }
  async installResult() {
    return { status: 'unavailable', reason: 'web', message: WEB_MESSAGE }
  }
  async createLink() {
    return {}
  }
  async inviteLink() {
    return {}
  }
  async qualifyReferral() {}
}
