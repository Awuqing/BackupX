import {themes as prismThemes} from 'prism-react-renderer';
import type {Config} from '@docusaurus/types';
import type * as Preset from '@docusaurus/preset-classic';

// BackupX 官方站点 — 托管在 GitHub Pages
// https://awuqing.github.io/BackupX/
const config: Config = {
  title: 'BackupX',
  tagline: 'Self-hosted backup orchestration for servers, databases, storage targets and remote agents',
  favicon: 'img/favicon.ico',

  future: {
    v4: true,
  },

  url: 'https://awuqing.github.io',
  baseUrl: '/BackupX/',

  organizationName: 'Awuqing',
  projectName: 'BackupX',
  deploymentBranch: 'gh-pages',
  trailingSlash: false,

  onBrokenLinks: 'throw',
  markdown: {
    hooks: {
      onBrokenMarkdownLinks: 'throw',
    },
  },

  i18n: {
    defaultLocale: 'en',
    locales: ['en', 'zh-Hans'],
    localeConfigs: {
      en: {label: 'English', direction: 'ltr', htmlLang: 'en-US'},
      // Keep the published /zh-Hans/ URL while loading the existing zh-CN
      // translation tree. Without path, Docusaurus silently falls back to the
      // English documents because i18n/zh-Hans does not exist.
      'zh-Hans': {label: '简体中文', direction: 'ltr', htmlLang: 'zh-CN', path: 'zh-CN'},
    },
  },

  presets: [
    [
      'classic',
      {
        docs: {
          sidebarPath: './sidebars.ts',
          editUrl: 'https://github.com/Awuqing/BackupX/edit/main/docs-site/',
          editLocalizedFiles: true,
        },
        blog: false,
        theme: {
          customCss: './src/css/custom.css',
        },
      } satisfies Preset.Options,
    ],
  ],

  themeConfig: {
    image: 'img/console/en/file-recovery.png',
    colorMode: {
      respectPrefersColorScheme: true,
    },
    navbar: {
      title: 'BackupX',
      logo: {
        alt: 'BackupX Logo',
        src: 'img/logo.svg',
      },
      items: [
        {
          to: '/docs/intro',
          position: 'left',
          label: 'Docs',
        },
        {
          type: 'dropdown',
          label: 'Deployment',
          position: 'left',
          items: [
            {label: 'Installation options', to: '/docs/getting-started/installation'},
            {label: 'Docker Compose', to: '/docs/deployment/docker'},
            {label: 'Linux with systemd', to: '/docs/deployment/bare-metal'},
            {label: 'Nginx reverse proxy', to: '/docs/deployment/nginx'},
            {label: 'Configuration', to: '/docs/deployment/configuration'},
          ],
        },
        {
          to: '/docs/features/file-recovery',
          label: 'File recovery',
          position: 'left',
        },
        {
          type: 'dropdown',
          label: 'Operations',
          position: 'left',
          items: [
            {label: 'Schedule calendar', to: '/docs/operations/schedule-calendar'},
            {label: 'Monitoring', to: '/docs/operations/monitoring'},
            {label: 'Notifications', to: '/docs/features/notifications'},
            {label: 'Security', to: '/docs/operations/security'},
            {label: 'Upgrade and rollback', to: '/docs/operations/upgrade-recovery'},
            {label: 'Troubleshooting', to: '/docs/operations/troubleshooting'},
          ],
        },
        {
          to: '/docs/reference/api',
          label: 'API',
          position: 'left',
        },
        {
          to: '/community',
          label: 'Community',
          position: 'right',
        },
        {
          type: 'localeDropdown',
          position: 'right',
        },
        {
          href: 'https://github.com/Awuqing/BackupX',
          label: 'GitHub',
          position: 'right',
        },
      ],
    },
    footer: {
      style: 'dark',
      links: [
        {
          title: 'Documentation',
          items: [
            {label: 'Introduction', to: '/docs/intro'},
            {label: 'Installation', to: '/docs/getting-started/installation'},
            {label: 'Quick Start', to: '/docs/getting-started/quick-start'},
            {label: 'Configuration', to: '/docs/deployment/configuration'},
          ],
        },
        {
          title: 'Backups',
          items: [
            {label: 'Backup types', to: '/docs/features/backup-types'},
            {label: 'Storage targets', to: '/docs/features/storage-backends'},
            {label: 'Remote agents', to: '/docs/features/multi-node'},
            {label: 'File recovery', to: '/docs/features/file-recovery'},
          ],
        },
        {
          title: 'Operations',
          items: [
            {label: 'Monitoring', to: '/docs/operations/monitoring'},
            {label: 'Security', to: '/docs/operations/security'},
            {label: 'Upgrade and rollback', to: '/docs/operations/upgrade-recovery'},
            {label: 'Troubleshooting', to: '/docs/operations/troubleshooting'},
          ],
        },
        {
          title: 'Project',
          items: [
            {label: 'GitHub', href: 'https://github.com/Awuqing/BackupX'},
            {label: 'Releases', href: 'https://github.com/Awuqing/BackupX/releases'},
            {label: 'Community', to: '/community'},
            {label: 'Sponsors', to: '/sponsors'},
          ],
        },
      ],
      copyright: `Copyright © ${new Date().getFullYear()} BackupX · Apache License 2.0`,
    },
    prism: {
      theme: prismThemes.github,
      darkTheme: prismThemes.dracula,
      additionalLanguages: ['bash', 'yaml', 'ini', 'json', 'go', 'sql', 'nginx'],
    },
  } satisfies Preset.ThemeConfig,
};

export default config;
