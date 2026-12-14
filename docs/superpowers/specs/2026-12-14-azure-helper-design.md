# Azure CLI helper review

For standard AKS in the default macOS kubeconfig, selection uses the existing Azure CLI session directly without approval or SSO. Follow the [security model](../../security/security-model.html#credential-helper-trust) for eligibility and origin binding.

For other configurations using kubelogin get-token with Azure CLI login, ask “Allow KubeSift to use your existing Azure credentials?” Explain that approval permits a local program to run on connection. Keep [helper review](../../security/security-model.html#credential-helper-trust), redaction, revocation and explicit connection. Other modes keep generic instructions.

For Finder launches on macOS, prefer the existing PATH. Resolve a missing bare kubelogin from the user's local bin or Homebrew and supply a missing Azure CLI directory only to the Azure CLI helper. Respect configured paths. Never execute a shell or start a login during discovery.
