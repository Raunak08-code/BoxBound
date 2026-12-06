import type { LevelThemeId } from '../engine/types.ts';


export interface LevelThemePalette {
  id: LevelThemeId;
  label: string;
  floorA: string;
  floorB: string;
  floorBorder: string;
  wallTop: string;
  wallFace: string;
  wallHighlight: string;
  wallShadow: string;
  targetGlow: string;
  targetRing: string;
  crateWood: string;
  crateTrim: string;
  crateLocked: string;
  crateLockedTrim: string;
  backdropGradient: string;
}

export const LEVEL_THEMES: Record<LevelThemeId, LevelThemePalette> = {
  courtyard: {
    id: 'courtyard',
    label: 'Sunlit Courtyard',
    floorA: '#2D3A4F',
    floorB: '#273346',
    floorBorder: '#1E293B',
    wallTop: '#D99B52',
    wallFace: '#9C622B',
    wallHighlight: '#F3C07A',
    wallShadow: '#5C3716',
    targetGlow: '#10B981',
    targetRing: '#6EE7B7',
    crateWood: '#C97B3A',
    crateTrim: '#8A4B1C',
    crateLocked: '#10B981',
    crateLockedTrim: '#047857',
    backdropGradient: 'from-[#172033] via-[#1C2840] to-[#111827]',
  },
  timber: {
    id: 'timber',
    label: 'Timber Depot',
    floorA: '#3B312B',
    floorB: '#332A24',
    floorBorder: '#241D18',
    wallTop: '#B4693E',
    wallFace: '#7C4323',
    wallHighlight: '#DC9266',
    wallShadow: '#4A2411',
    targetGlow: '#F59E0B',
    targetRing: '#FCD34D',
    crateWood: '#D48C46',
    crateTrim: '#8F5320',
    crateLocked: '#F59E0B',
    crateLockedTrim: '#B45309',
    backdropGradient: 'from-[#1F1814] via-[#281E18] to-[#14100E]',
  },
  conservatory: {
    id: 'conservatory',
    label: 'Mossy Conservatory',
    floorA: '#233D38',
    floorB: '#1E3530',
    floorBorder: '#162723',
    wallTop: '#6B8E6E',
    wallFace: '#436347',
    wallHighlight: '#96B899',
    wallShadow: '#263C29',
    targetGlow: '#38BDF8',
    targetRing: '#7DD3FC',
    crateWood: '#C48144',
    crateTrim: '#7D4A1F',
    crateLocked: '#14B8A6',
    crateLockedTrim: '#0F766E',
    backdropGradient: 'from-[#11221F] via-[#162C28] to-[#0B1715]',
  },
  quarry: {
    id: 'quarry',
    label: 'Cobalt Quarry',
    floorA: '#2B3548',
    floorB: '#242D3E',
    floorBorder: '#1A212E',
    wallTop: '#64748B',
    wallFace: '#475569',
    wallHighlight: '#94A3B8',
    wallShadow: '#1E293B',
    targetGlow: '#FB923C',
    targetRing: '#FDBA74',
    crateWood: '#D9823B',
    crateTrim: '#924D18',
    crateLocked: '#22C55E',
    crateLockedTrim: '#15803D',
    backdropGradient: 'from-[#131B29] via-[#192336] to-[#0D131D]',
  },
  vault: {
    id: 'vault',
    label: 'Lantern Vault',
    floorA: '#312A45',
    floorB: '#2A233B',
    floorBorder: '#1E192B',
    wallTop: '#8B7BA8',
    wallFace: '#5B4C75',
    wallHighlight: '#B4A7CC',
    wallShadow: '#342A47',
    targetGlow: '#FBBF24',
    targetRing: '#FDE68A',
    crateWood: '#CF8441',
    crateTrim: '#8A4E1E',
    crateLocked: '#10B981',
    crateLockedTrim: '#047857',
    backdropGradient: 'from-[#181326] via-[#211A33] to-[#110D1B]',
  },
};
