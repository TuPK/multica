import type { ConnectApi } from "../../preload";

declare global {
  interface Window {
    connect: ConnectApi;
  }
}

export {};
