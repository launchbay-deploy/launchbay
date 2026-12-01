# User Authentication

We need to implement a way for users to authenticate. We will add support for multiple auth methods. For now we will implement support for a simple username/password.

Since we want to support the ability for a user to have multiple identities (such as a google account as well as a github account and basic username/password), we will need to store the user's identities in a separate table.
