package com.shop

import io.branch.referral.Branch

class MainActivity {
  fun onStart() {
    Branch.sessionBuilder(this).withCallback { params, error -> }.withData(null).init()
  }
}
