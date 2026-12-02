const DEFAULT_APP_URL = "https://app.delegora.io.vn";

// Sign-up is the call to action; the guide lives on the main Delegora landing page.
export const APP_SIGNUP_URL = `${(import.meta.env.PUBLIC_APP_URL || DEFAULT_APP_URL).replace(/\/+$/, "")}/signup`;
export const GUIDE_URL = "https://delegora.io.vn/huong-dan/";
export const SITE_URL = "https://delegora.io.vn";
