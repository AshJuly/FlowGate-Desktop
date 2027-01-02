import React from 'react';

interface IconProps {
  size?: number;
  className?: string;
}

export const FluentOverviewIcon: React.FC<IconProps> = ({ size = 18, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <rect x="2.75" y="2.75" width="6" height="6" rx="1.5" />
    <rect x="11.25" y="2.75" width="6" height="6" rx="1.5" />
    <rect x="2.75" y="11.25" width="6" height="6" rx="1.5" />
    <rect x="11.25" y="11.25" width="6" height="6" rx="1.5" />
  </svg>
);

export const FluentNodesIcon: React.FC<IconProps> = ({ size = 18, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <circle cx="10" cy="10" r="7.25" />
    <path d="M2.9 10h14.2M10 2.75c2.2 2.1 3.3 4.5 3.3 7.25s-1.1 5.15-3.3 7.25M10 2.75C7.8 4.85 6.7 7.25 6.7 10s1.1 5.15 3.3 7.25" />
  </svg>
);

export const FluentRulesIcon: React.FC<IconProps> = ({ size = 18, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <circle cx="4.5" cy="5" r="1.75" />
    <circle cx="15.5" cy="5" r="1.75" />
    <circle cx="15.5" cy="15" r="1.75" />
    <circle cx="4.5" cy="15" r="1.75" />
    <path d="M6.25 5h3.25a2 2 0 0 1 2 2v6a2 2 0 0 0 2 2h.25M6.25 15h2.25a2 2 0 0 0 2-2V7a2 2 0 0 1 2-2h1.25" />
  </svg>
);

export const FluentConnectionsIcon: React.FC<IconProps> = ({ size = 18, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="M2.5 10h3.2l2.1-5.5 3.4 11 2.2-5.5h4.1" />
  </svg>
);

export const FluentSubscriptionsIcon: React.FC<IconProps> = ({ size = 18, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="M16.5 10a6.5 6.5 0 1 1-1.7-4.4" />
    <path d="M16.5 3.5v3.25h-3.25" />
    <path d="M10 6.75V10l2.25 1.5" />
  </svg>
);

export const FluentSettingsIcon: React.FC<IconProps> = ({ size = 18, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <circle cx="10" cy="10" r="2.6" />
    <path d="M10 2.75v1.6M10 15.65v1.6M2.75 10h1.6M15.65 10h1.6M4.87 4.87l1.13 1.13M14 14l1.13 1.13M15.13 4.87 14 6M6 14l-1.13 1.13" />
  </svg>
);

export const FluentSearchIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <circle cx="9" cy="9" r="5.75" />
    <path d="m16.5 16.5-3.4-3.4" />
  </svg>
);

export const FluentChevronIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="m5.5 7.5 4.5 4.75 4.5-4.75" />
  </svg>
);

export const FluentChevronRightIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="m7.5 5 5 5-5 5" />
  </svg>
);

export const FluentArrowDownIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="M10 4v12M5.5 11.5 10 16l4.5-4.5" />
  </svg>
);

export const FluentArrowUpIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="M10 16V4M5.5 8.5 10 4l4.5 4.5" />
  </svg>
);

export const FluentPlusIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" className={className} aria-hidden="true">
    <path d="M10 4.25v11.5M4.25 10h11.5" />
  </svg>
);

export const FluentMoreIcon: React.FC<IconProps> = ({ size = 16, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="currentColor" className={className} aria-hidden="true">
    <circle cx="5" cy="10" r="1.4" />
    <circle cx="10" cy="10" r="1.4" />
    <circle cx="15" cy="10" r="1.4" />
  </svg>
);

export const FluentRefreshIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="M16.25 10a6.25 6.25 0 1 1-1.6-4.2" />
    <path d="M16.25 3.75v3.25H13" />
  </svg>
);

export const FluentShieldIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="M10 2.75 4 5.2v4.3c0 3.7 2.55 6.9 6 7.75 3.45-.85 6-4.05 6-7.75V5.2L10 2.75Z" />
  </svg>
);

export const FluentLayersIcon: React.FC<IconProps> = ({ size = 15, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="M10 3 2.75 6.75 10 10.5l7.25-3.75L10 3Z" />
    <path d="M2.75 10.25 10 14l7.25-3.75M2.75 13.75 10 17.5l7.25-3.75" />
  </svg>
);

export const FluentPulseIcon: React.FC<IconProps> = ({ size = 14, className }) => (
  <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
    <path d="M2.5 10.5h3.2l2-5 3.2 9.5 2-4.5h4.6" />
  </svg>
);

export const FluentSunMoonIcon: React.FC<{ dark: boolean; size?: number }> = ({ dark, size = 15 }) =>
  dark ? (
    <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <circle cx="10" cy="10" r="3.5" />
      <path d="M10 2.5v1.6M10 15.9v1.6M2.5 10h1.6M15.9 10h1.6M4.7 4.7l1.1 1.1M14.2 14.2l1.1 1.1M15.3 4.7l-1.1 1.1M5.8 14.2l-1.1 1.1" />
    </svg>
  ) : (
    <svg width={size} height={size} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M15.8 12.2A6.5 6.5 0 0 1 7.8 4.2a6.5 6.5 0 1 0 8 8Z" />
    </svg>
  );
