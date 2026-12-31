import React, { useEffect } from 'react';
import branch from 'react-native-branch';
import { navigate } from './nav';

export default function App({ userId }: { userId?: string }) {
  useEffect(() => {
    if (userId) branch.setIdentity(userId);
    const stop = branch.subscribe(({ error, params }) => {
      if (error || !params) return;
      if (params['+clicked_branch_link']) navigate(`/${params['$deeplink_path']}`, params.coupon);
    });
    branch.getLatestReferringParams().then((p) => console.log('opened with', p));
    return stop;
  }, [userId]);
  return null;
}
