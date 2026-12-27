import type {ReactNode} from 'react';
import Link from '@docusaurus/Link';
import Translate, {translate} from '@docusaurus/Translate';
import Layout from '@theme/Layout';
import DocIcon from '@site/src/components/DocIcon';
import HomepageHero from '@site/src/components/HomepageHero';
import HomepageFeatures from '@site/src/components/HomepageFeatures';
import styles from './index.module.css';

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
        <nav id="community" className={styles.community}
          aria-label={translate({id: 'home.community', message: 'Participate in BackupX'})}>
          <div className={`container ${styles.links}`}>
            <Link to="/community">
              <DocIcon name="users" size={18} />
              <Translate id="home.contributors">Community and contributors</Translate>
            </Link>
            <Link to="https://github.com/Awuqing/BackupX/issues">
              <DocIcon name="wrench" size={18} />
              <Translate id="home.issue">Report an issue</Translate>
              <DocIcon name="external" size={14} />
            </Link>
            <Link to="/docs/development/contributing">
              <DocIcon name="bookOpen" size={18} />
              <Translate id="community.path.guide">Contribution guide</Translate>
            </Link>
            <Link to="/sponsors">
              <DocIcon name="heart" size={18} />
              <Translate id="community.sponsor.cta">Sponsor BackupX</Translate>
            </Link>
          </div>
        </nav>
      </main>
    </Layout>
  );
}
