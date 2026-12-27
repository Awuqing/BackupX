import type {ReactNode} from 'react';
import Link from '@docusaurus/Link';
import Translate from '@docusaurus/Translate';
import Heading from '@theme/Heading';
import DocIcon from '@site/src/components/DocIcon';
import HomepageShowcase from '@site/src/components/HomepageShowcase';
import styles from './styles.module.css';

export default function HomepageHero(): ReactNode {
  return (
    <header className={styles.hero}>
      <div className={`container ${styles.heroGrid}`}>
        <div className={styles.intro}>
          <div className={styles.platform}>
            <DocIcon name="server" size={18} />
            <Translate id="home.platform">Self-hosted on Linux</Translate>
          </div>
          <Heading as="h1" className={styles.title}>
            <Translate id="home.backup">Schedule backups.</Translate>{' '}
            <span><Translate id="home.recover">Restore a single file.</Translate></span>
          </Heading>
          <p className={styles.summary}>
            <Translate id="home.summary">
              BackupX saves files and databases from multiple servers to local disks or cloud storage. Check verification results and search older backups for deleted files.
            </Translate>
          </p>
          <div className={styles.actions}>
            <Link className={styles.install} to="/docs/getting-started/installation">
              <Translate id="home.install">Install BackupX</Translate>
              <DocIcon name="arrowRight" size={18} />
            </Link>
            <Link className={styles.browse} to="#guides-title">
              <DocIcon name="bookOpen" size={17} />
              <Translate id="home.guides">Browse guides</Translate>
            </Link>
          </div>
          <Link className={styles.source} to="https://github.com/Awuqing/BackupX">
            <DocIcon name="github" size={16} />
            <Translate id="home.source">Open source under Apache 2.0</Translate>
            <DocIcon name="external" size={14} />
          </Link>
        </div>
        <HomepageShowcase />
      </div>
    </header>
  );
}
