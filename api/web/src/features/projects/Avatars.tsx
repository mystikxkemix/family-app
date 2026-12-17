import { useI18n } from '../../i18n';
import { useMe } from '../../lib/session';

/** One color per household member, in the order of the members list. */
const avatarColors = ['#5e8bd8', '#b06ad1', '#3aa57a', '#e0883b', '#d9577a', '#4fa3b5'];

/** "Alex" → "AL", "Marie Claire" → "MC". */
export function initials(name: string): string {
  const words = name.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return '?';
  if (words.length === 1) return words[0].slice(0, 2).toUpperCase();
  return (words[0][0] + words[1][0]).toUpperCase();
}

/** A member's name, initials and color; a member who left is "Former member" in gray. */
export function useMemberLook() {
  const { t } = useI18n();
  const me = useMe();
  return (id: string) => {
    const index = me.members.findIndex((member) => member.id === id);
    if (index < 0) return { name: t('tasks.formerMember'), initials: '?', color: '#9a9490' };
    const name = me.members[index].displayName;
    return { name, initials: initials(name), color: avatarColors[index % avatarColors.length] };
  };
}

/** Small overlapping circles with the initials of the assignees. */
export function Avatars({ userIds }: { userIds: string[] }) {
  const look = useMemberLook();
  if (userIds.length === 0) return null;
  return (
    <span className="avatars">
      {userIds.map((id) => {
        const member = look(id);
        return (
          <span key={id} className="avatar" style={{ background: member.color }} title={member.name} aria-label={member.name}>
            {member.initials}
          </span>
        );
      })}
    </span>
  );
}
