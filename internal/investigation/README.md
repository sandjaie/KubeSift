# Investigation reads

The chat service creates a run per approved investigation. tools.go validates structured calls and scope.go resolves local references and one-use scope decisions. Only the native reader consumes the resolved read. The model never supplies a connection or API path.
