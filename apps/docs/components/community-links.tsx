type CommunityLinksProps = {
  xDescription: string;
};

export function CommunityLinks({ xDescription }: CommunityLinksProps) {
  const links = [
    {
      label: "X（Twitter）",
      href: "https://x.com/DelegoraAI",
      description: xDescription,
      Icon: XMark,
    },
  ];

  return (
    <ul>
      {links.map(({ label, href, description, Icon }) => (
        <li key={label}>
          <a href={href} target="_blank" rel="noreferrer">
            <Icon className="mr-1.5 inline-block size-4 align-[-0.125em]" />
            {label}
          </a>{" "}
          — {description}
        </li>
      ))}
    </ul>
  );
}

function XMark({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      aria-hidden="true"
      className={className}
      fill="currentColor"
    >
      <path d="M18.244 2.25h3.308l-7.227 8.26 8.502 11.24H16.17l-5.214-6.817L4.99 21.75H1.68l7.73-8.835L1.254 2.25H8.08l4.713 6.231zm-1.161 17.52h1.833L7.084 4.126H5.117z" />
    </svg>
  );
}
