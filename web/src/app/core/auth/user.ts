/** The logged-in user, as returned by /api/v1/auth/login and /api/v1/auth/me. */
export interface User {
  id: number;
  email: string;
  name: string;
}
