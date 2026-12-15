import { create } from "zustand";

interface ConnectMachineBannerState {
  dismissed: boolean;
  dismiss: () => void;
}

/**
 * Whether the "connect a machine" banner on Home was put away in this browsing
 * session. In memory only: a reload brings the banner back.
 */
export const useConnectMachineBanner = create<ConnectMachineBannerState>()((set) => ({
  dismissed: false,
  dismiss: () => set({ dismissed: true }),
}));
