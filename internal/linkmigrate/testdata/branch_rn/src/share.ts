import branch from 'react-native-branch';

export async function shareProduct(id: string) {
  const buo = await branch.createBranchUniversalObject(`product/${id}`, { title: 'Look at this' });
  const { url } = await buo.generateShortUrl({ feature: 'share', channel: 'app' }, {});
  return url;
}
