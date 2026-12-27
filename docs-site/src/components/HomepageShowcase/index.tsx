import {useRef, useState, type KeyboardEvent, type ReactNode} from 'react';
import Translate, {translate} from '@docusaurus/Translate';
import {PageMetadata} from '@docusaurus/theme-common';
import useBaseUrl from '@docusaurus/useBaseUrl';
import useDocusaurusContext from '@docusaurus/useDocusaurusContext';
import Link from '@docusaurus/Link';
import DocIcon, {type DocIconName} from '@site/src/components/DocIcon';
import styles from './styles.module.css';

type Workflow = {
  screen: string;
  mobile: string;
  icon: DocIconName;
  label: string;
  alt: string;
  example: string;
  guide: string;
  to: string;
};

const workflows: Workflow[] = [
  {
    screen: 'file-recovery',
    mobile: 'mobile-file-history',
    icon: 'restore',
    label: translate({id: 'preview.restore', message: 'Restore'}),
    alt: translate({
      id: 'preview.restore.alt',
      message: 'The file website/config/routes.json is present in backup #42 and missing from #43.',
    }),
    example: translate({
      id: 'preview.restore.example',
      message: 'Missing routes.json in #43? Open #42 and restore the file to a new directory.',
    }),
    guide: translate({id: 'preview.restore.guide', message: 'Restore a file'}),
    to: '/docs/features/file-recovery',
  },
  {
    screen: 'backup-tasks',
    mobile: 'mobile-tasks',
    icon: 'database',
    label: translate({id: 'preview.backup', message: 'Backups'}),
    alt: translate({
      id: 'preview.backup.alt',
      message: 'The website task targets S3 every day at 02:00 and retains backups for 30 days.',
    }),
    example: translate({
      id: 'preview.backup.example',
      message: 'Back up the website to S3 at 02:00 each day and keep 30 days of backups.',
    }),
    guide: translate({id: 'preview.backup.guide', message: 'Create a task'}),
    to: '/docs/getting-started/quick-start',
  },
  {
    screen: 'reports',
    mobile: 'mobile-reports',
    icon: 'shield',
    label: translate({id: 'preview.verify', message: 'Verify'}),
    alt: translate({
      id: 'preview.verify.alt',
      message: 'The compliance report links backup #43 to successful deep verification #33.',
    }),
    example: translate({
      id: 'preview.verify.example',
      message: 'Deep verification restored backup #43 in isolation and checked the files.',
    }),
    guide: translate({id: 'preview.verify.guide', message: 'Test a restore'}),
    to: translate({
      id: 'guides.verify.url',
      message: '/docs/features/backup-types#verification-and-recovery-drills',
    }),
  },
  {
    screen: 'schedule-preview',
    mobile: 'mobile-trial',
    icon: 'clock',
    label: translate({id: 'preview.schedule', message: 'Schedule'}),
    alt: translate({
      id: 'preview.schedule.alt',
      message: 'Shifting the Orders database backup by 15 minutes keeps all 39 runs in the seven-day preview.',
    }),
    example: translate({
      id: 'preview.schedule.example',
      message: 'A 15-minute shift takes simultaneous starts from 13 to 0 for this task.',
    }),
    guide: translate({id: 'preview.schedule.guide', message: 'Preview a change'}),
    to: '/docs/operations/schedule-calendar',
  },
];

export default function HomepageShowcase(): ReactNode {
  const {i18n} = useDocusaurusContext();
  const directory = `/img/console/${i18n.currentLocale === 'zh-Hans' ? 'zh' : 'en'}`;
  const images = useBaseUrl(directory);
  const [active, setActive] = useState(0);
  const tabs = useRef<HTMLDivElement>(null);
  const viewer = useRef<HTMLDialogElement>(null);
  const current = workflows[active];

  function moveTab(event: KeyboardEvent<HTMLButtonElement>) {
    const last = workflows.length - 1;
    let next = active;
    switch (event.key) {
      case 'ArrowRight': next = active === last ? 0 : active + 1; break;
      case 'ArrowLeft': next = active === 0 ? last : active - 1; break;
      case 'Home': next = 0; break;
      case 'End': next = last; break;
      default: return;
    }
    event.preventDefault();
    setActive(next);
    tabs.current?.querySelectorAll('button')[next]?.focus();
  }

  const picture = (
    <picture>
      <source media="(max-width: 560px)" srcSet={`${images}/${current.mobile}.png`} width={390} height={844} />
      <img src={`${images}/${current.screen}.png`} alt={current.alt} width={1440} height={960} />
    </picture>
  );

  return (
    <div className={styles.showcase}>
      <PageMetadata image={`${directory}/${workflows[0].screen}.png`} />
      <div ref={tabs} className={styles.tabs} role="tablist"
        aria-label={translate({id: 'preview.label', message: 'BackupX console examples'})}>
        {workflows.map((item, index) => (
          <button
            key={item.screen}
            id={`tab-${item.screen}`}
            className={styles.tab}
            type="button"
            role="tab"
            aria-selected={active === index}
            aria-controls="console-example"
            tabIndex={active === index ? 0 : -1}
            onClick={() => setActive(index)}
            onKeyDown={moveTab}>
            <DocIcon name={item.icon} size={17} />
            {item.label}
          </button>
        ))}
      </div>
      <div id="console-example" role="tabpanel" aria-labelledby={`tab-${current.screen}`}>
        <button
          className={styles.preview}
          data-screen={current.screen}
          type="button"
          aria-haspopup="dialog"
          aria-label={translate({id: 'preview.expand', message: 'Enlarge the console screenshot'})}
          onClick={() => viewer.current?.showModal()}>
          {picture}
          <span className={styles.expand}><DocIcon name="expand" size={20} /></span>
        </button>
        <div className={styles.caption}>
          <p>{current.example}</p>
          <Link to={current.to}>
            {current.guide}
            <DocIcon name="arrowRight" size={16} />
          </Link>
        </div>
      </div>
      <dialog
        ref={viewer}
        className={styles.viewer}
        aria-labelledby="viewer-title"
        onClick={event => {
          if (event.target === event.currentTarget) viewer.current?.close();
        }}>
        <form method="dialog" className={styles.toolbar}>
          <span id="viewer-title">
            {current.label} · <Translate id="preview.sample">Sample data</Translate>
          </span>
          <button type="submit" aria-label={translate({id: 'preview.close', message: 'Close screenshot'})}>
            <DocIcon name="close" />
          </button>
        </form>
        {picture}
      </dialog>
    </div>
  );
}
