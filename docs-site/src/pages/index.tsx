import type {ReactNode} from 'react';
import {translate} from '@docusaurus/Translate';
import Layout from '@theme/Layout';
import HomepageHero from '@site/src/components/HomepageHero';
import HomepageFeatures from '@site/src/components/HomepageFeatures';
import HomepageCommunity from '@site/src/components/HomepageCommunity';

export default function Home(): ReactNode {
  return (
    <Layout
      title={translate({id: 'home.pageTitle', message: 'Self-hosted backups and file recovery'})}
      description={translate({
        id: 'home.pageDescription',
        message: 'Deploy BackupX on Linux to schedule file and database backups, verify results and restore selected files from earlier versions.',
      })}>
      <main>
        <HomepageHero />
        <HomepageFeatures />
        <HomepageCommunity />
      </main>
    </Layout>
  );
}
