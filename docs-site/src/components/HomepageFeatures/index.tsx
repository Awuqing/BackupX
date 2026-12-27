import {useState, type ReactNode} from 'react';
import Link from '@docusaurus/Link';
import Translate, {translate} from '@docusaurus/Translate';
import Heading from '@theme/Heading';
import DocIcon, {type DocIconName} from '@site/src/components/DocIcon';
import styles from './styles.module.css';

type GuideGroup = {
  icon: DocIconName;
  title: string;
  links: {title: string; to: string; keywords?: string}[];
};

const groups: GuideGroup[] = [
  {
    icon: 'server',
    title: translate({id: 'guides.deploy', message: 'Deployment'}),
    links: [
      {
        title: translate({id: 'guides.docker', message: 'Start with Docker Compose'}),
        to: '/docs/deployment/docker',
        keywords: 'install container 安装 容器',
      },
      {
        title: translate({id: 'guides.linux', message: 'Install on Linux with systemd'}),
        to: '/docs/deployment/bare-metal',
        keywords: 'binary source 二进制 源码 裸机',
      },
      {
        title: translate({id: 'guides.config', message: 'Configure the server'}),
        to: '/docs/deployment/configuration',
        keywords: 'config.yaml environment variables 环境变量',
      },
      {
        title: translate({id: 'guides.proxy', message: 'Set up an Nginx reverse proxy'}),
        to: '/docs/deployment/nginx',
        keywords: 'tls https 证书',
      },
      {
        title: translate({id: 'guides.agents', message: 'Connect remote agents'}),
        to: '/docs/features/multi-node',
        keywords: 'windows linux cluster ssh 集群 节点',
      },
    ],
  },
  {
    icon: 'database',
    title: translate({id: 'guides.backup', message: 'Backups'}),
    links: [
      {
        title: translate({id: 'guides.first', message: 'Run your first backup'}),
        to: '/docs/getting-started/quick-start',
        keywords: 'quick start 快速开始',
      },
      {
        title: translate({id: 'guides.storage', message: 'Connect local or cloud storage'}),
        to: '/docs/features/storage-backends',
        keywords: 's3 webdav sftp ftp rclone oss cos google drive 磁盘 对象存储',
      },
      {
        title: translate({id: 'guides.types', message: 'Back up files and databases'}),
        to: '/docs/features/backup-types',
        keywords: 'mysql postgresql sqlite mongodb sql server sap hana cdc',
      },
      {
        title: translate({id: 'guides.schedule', message: 'Set a backup schedule'}),
        to: translate({
          id: 'guides.schedule.url',
          message: '/docs/features/backup-types#schedule-and-maintenance-windows',
        }),
        keywords: 'cron maintenance window 定时 计划',
      },
      {
        title: translate({id: 'guides.calendar', message: 'Preview changes in the calendar'}),
        to: '/docs/operations/schedule-calendar',
        keywords: 'schedule calendar cron verification ics .ics export overlap 试排 验证 同秒 冲突 导出',
      },
    ],
  },
  {
    icon: 'restore',
    title: translate({id: 'guides.restore', message: 'Recovery'}),
    links: [
      {
        title: translate({id: 'guides.files', message: 'Find and restore deleted files'}),
        to: '/docs/features/file-recovery',
        keywords: 'search versions compare history 搜索 历史 版本 对比 误删',
      },
      {
        title: translate({id: 'guides.verify', message: 'Verify backups and test restores'}),
        to: translate({
          id: 'guides.verify.url',
          message: '/docs/features/backup-types#verification-and-recovery-drills',
        }),
        keywords: 'deep verification sqlite 深度验证',
      },
      {
        title: translate({id: 'guides.replica', message: 'Restore from a replica'}),
        to: translate({
          id: 'guides.replica.url',
          message: '/docs/features/backup-types#recover-from-another-storage-target',
        }),
        keywords: 'copy storage replication 复制 存储',
      },
      {
        title: translate({id: 'guides.pitr', message: 'MySQL point-in-time recovery'}),
        to: '/docs/features/mysql-pitr',
        keywords: 'binlog pitr database 数据库',
      },
      {
        title: translate({id: 'guides.upgrade', message: 'Upgrade or roll back BackupX'}),
        to: '/docs/operations/upgrade-recovery',
        keywords: 'rollback control plane 控制面',
      },
    ],
  },
  {
    icon: 'monitor',
    title: translate({id: 'guides.operate', message: 'Operations'}),
    links: [
      {
        title: translate({id: 'guides.monitor', message: 'Monitor backup health'}),
        to: '/docs/operations/monitoring',
        keywords: 'prometheus metrics alerts 指标 告警',
      },
      {
        title: translate({id: 'guides.notify', message: 'Configure notifications'}),
        to: '/docs/features/notifications',
        keywords: 'email webhook telegram alerts 邮件 告警',
      },
      {
        title: translate({id: 'guides.secure', message: 'Secure the server'}),
        to: '/docs/operations/security',
        keywords: 'security access audit 权限 审计',
      },
      {
        title: translate({id: 'guides.cli', message: 'Use the command line'}),
        to: '/docs/reference/cli',
        keywords: 'cli terminal shell 终端',
      },
      {
        title: translate({id: 'guides.troubleshoot', message: 'Troubleshoot failures'}),
        to: '/docs/operations/troubleshooting',
        keywords: 'errors logs 错误 日志 失败',
      },
    ],
  },
];

export default function HomepageFeatures(): ReactNode {
  const [query, setQuery] = useState('');
  const terms = query.trim().toLowerCase().split(/\s+/);
  const matches = groups.map(group => ({
    ...group,
    links: group.links.filter(link => {
      const text = [group.title, link.title].join(' ').toLowerCase();
      const keywords = link.keywords?.split(' ');
      return terms.every(term => text.includes(term) || keywords?.some(word => word.startsWith(term)));
    }),
  }));
  const count = matches.reduce((total, group) => total + group.links.length, 0);

  return (
    <section id="guides" className={styles.section} aria-labelledby="guides-title">
      <div className="container">
        <div className={styles.header}>
          <Heading as="h2" id="guides-title" className={styles.title}>
            <Translate id="guides.title">Guides by task</Translate>
          </Heading>
          <label className={styles.search}>
            <DocIcon name="search" size={18} />
            <input
              type="search"
              value={query}
              onChange={event => setQuery(event.target.value)}
              aria-controls="guide-results"
              aria-label={translate({id: 'guides.filter', message: 'Filter guides by task or technology'})}
              placeholder={translate({id: 'guides.placeholder', message: 'Filter by Docker, S3, MySQL…'})}
            />
          </label>
        </div>
        <div role="status" className={count > 0 ? styles.resultCount : styles.empty}>
          {count === 0 ? (
            <Translate id="guides.empty">No matching guides. Try a shorter term or clear the filter.</Translate>
          ) : (
            <Translate id="guides.count" values={{count}}>{'Matching guides ({count})'}</Translate>
          )}
        </div>
        <div className={styles.groups} id="guide-results">
          {matches.map(group => group.links.length > 0 && (
            <div key={group.icon}>
              <Heading as="h3" className={styles.groupTitle}>
                <DocIcon name={group.icon} size={20} />
                {group.title}
              </Heading>
              <ul className={styles.list}>
                {group.links.map(link => (
                  <li key={link.to}>
                    <Link to={link.to}>{link.title}</Link>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}
