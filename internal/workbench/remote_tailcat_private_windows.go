//go:build !js && !android && !ios && windows

package workbench

import "golang.org/x/sys/windows"

// POSIX mode bits alone do not protect a Windows private key. Remove inherited
// grants before the CLI creates either its staging key or the final identity.
func restrictTailcatDirectory(path string) error { return restrictTailcatIdentity(path) }

func restrictTailcatIdentity(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}
