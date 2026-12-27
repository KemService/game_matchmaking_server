# Accounts and permissions

[← Admin page guide](../admin.md)

## Sign in

The first account comes from `ADMIN_INIT_USER` and `ADMIN_INIT_PASSWORD`. It is created only while the `admin_users` table is empty, so changing `ADMIN_INIT_PASSWORD` later does not overwrite a password changed in the Admin page.

The first account is root (`super_admin`) with Read + Write.

More than `ADMIN_LOGIN_MAX_FAILURES` failed sign-ins within `ADMIN_LOGIN_WINDOW_SEC` seconds, counted by username and IP, blocks further attempts for a while with a rate limit error.

A session lasts `ADMIN_SESSION_TTL_MIN` minutes (default 720) and is extended while in use. **Sign out** is at the bottom of the menu.

## Register an Admin account

New users register at `http://127.0.0.1:8081/register`, or through the registration link on the sign-in page.

- Username: 3–64 characters, letters, digits, dot, underscore or hyphen. Unique, case-insensitive.
- Display name: required, 1–64 characters.
- Email: required, valid format, at most 254 characters, unique, case-insensitive. No verification mail is sent.
- Password: 8–128 characters.
- At most 10 registrations per IP per minute.

A new account waits for approval. After registering, the user is signed in and sees only "Your account is awaiting approval" and **Sign out** until root approves it.

A newly approved account has Read permission.

## Permissions

| Account type | Permissions |
|---|---|
| Root | Read + Write. The only account that manages Admin accounts |
| Admin · Read + Write | View data and change games, Registration Keys and game servers |
| Admin · Read | View the overview, games, Registration Keys, game servers and audit log; may Ping a server to see the result without changing its state. Other change buttons are hidden |

The current permission is shown under the username at the bottom of the menu.

## Manage Admin accounts

Only root sees these two menu items.

### Pending Approvals

Path: `/admin-users/pending`.

- Approve: the account becomes active with Read permission.
- Reject: the pending account is deleted. The audit log keeps its username.

### Accounts

Path: `/admin-users`.

- Filter by active or disabled status.
- Switch permission between Read and Read + Write.
- Disable an active account. All its sessions are removed and it cannot sign in.
- Enable a disabled account.

Root cannot change its own permission and the root account cannot be disabled.

## Profile

Path: `/account/profile` (**Profile** in the menu).

Change your own display name and email, with the same rules as registration. The username cannot change. Accounts created before these two fields existed, including root, leave them empty until filled in here; meanwhile the menu shows the username.

Root sees each account's display name and email on the Accounts and Pending Approvals pages; empty values show as —. The audit log records the old and new display name, and only the fact that the email changed, not the address.

## Change password

Path: `/account/password`.

Enter the current password and the new one (8–128 characters). Your other sessions are signed out; the current one stays.
