/*
Purpose: Let users grant KubeSift access to an existing kubeconfig.
Used by: The Kubernetes sources settings screen.
Responsibilities: Choose a local file and associate its access grant with its source.
Important: Only the native dialog chooses the file. Credentials stay in Go.
*/
package desktop

import (
	"github.com/sandjaie/KubeSift/internal/model"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *ExplorerService) ChooseKubeconfig() error {
	app := application.Get()
	if app == nil {
		return model.Fail("unavailable", "Choose a kubeconfig in the desktop app.")
	}
	path, err := app.Dialog.OpenFile().SetTitle("Choose kubeconfig").CanChooseFiles(true).CanChooseDirectories(false).ShowHiddenFiles(true).PromptForSingleSelection()
	if err != nil {
		return model.Fail("unavailable", "The file chooser could not open.")
	}
	if path == "" {
		return nil
	}
	c, err := s.get()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	source, err := c.AddSource(path)
	if err != nil {
		return err
	}
	if !rememberSourceFile(source.SourceID, source.Path) {
		if err := c.RemoveSource(source.SourceID, true); err != nil {
			return err
		}
		return model.Fail("invalid_source", "macOS could not remember access. Choose the kubeconfig again.")
	}
	return nil
}
