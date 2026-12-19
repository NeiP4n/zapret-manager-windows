//go:build windows

package osx

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const consoleInstallDir = "cli"
const consoleInstallName = "zmc.exe"
const consoleOwnerAdmin = "S-1-5-32-544"
const consoleOwnerSystem = "S-1-5-18"
const consoleSIDUsers = "S-1-5-32-545"
const consoleTrustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
const consoleInstallSDDL = "O:BAG:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;BU)"
const consoleRXMask uint32 = 0x1200a9
const consoleFullMask uint32 = 0x1f01ff

func consoleInstallSecurity() (*windows.SecurityAttributes, error) {
	sd, err := windows.SecurityDescriptorFromString(consoleInstallSDDL)
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, nil
}

func openConsoleInstallObject(path string, directory, protected, volumeRoot bool) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	access := uint32(windows.READ_CONTROL | windows.FILE_READ_ATTRIBUTES)
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
	if !directory {
		access |= windows.GENERIC_READ
		share = windows.FILE_SHARE_READ
	}
	h, err := windows.CreateFile(name, access, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, err
	}
	check := func() error {
		var info windows.ByHandleFileInformation
		if err := windows.GetFileInformationByHandle(h, &info); err != nil {
			return err
		}
		if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory {
			return errors.New("unexpected object type or reparse point")
		}
		if !directory && info.NumberOfLinks != 1 {
			return errors.New("linked executable refused")
		}
		sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return err
		}
		return checkConsoleInstallACL(sd, directory, protected, volumeRoot)
	}
	if err = check(); err != nil {
		windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}

func checkConsoleInstallACL(sd *windows.SECURITY_DESCRIPTOR, directory, protected, volumeRoot bool) error {
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return errors.New("missing object owner")
	}
	trusted := func(sid string) bool {
		return sid == consoleOwnerAdmin || sid == consoleOwnerSystem || (!protected && sid == consoleTrustedInstaller)
	}
	if !trusted(owner.String()) {
		return errors.New("object owner is not trusted")
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return errors.New("missing object ACL")
	}
	if protected {
		control, _, err := sd.Control()
		if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
			return errors.New("object ACL inherits permissions")
		}
	}
	var sys, admin, users uint32
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil || ace == nil {
			return errors.New("invalid object ACL entry")
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 && !protected {
			continue
		}
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE && !protected {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceSize < 16 {
			return errors.New("unsupported object ACL entry")
		}
		// Standard allow ACEs append a variable-length SID after their 8-byte header/mask.
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		mask := expandConsoleFileRights(uint32(ace.Mask))
		switch sid {
		case consoleOwnerSystem:
			sys |= mask
		case consoleOwnerAdmin:
			admin |= mask
		case consoleSIDUsers:
			users |= mask
		}
		allowed := consoleRXMask
		// Standard Windows lets users create entries in ProgramData containers
		// (write data/EA/attributes and append data) without DELETE_CHILD. These
		// inherited rights flow down to existing ancestor folders such as
		// ProgramData\ZapretManager, but never grant rights to replace the exe.
		if !protected && directory {
			allowed |= 0x6 | 0x10 | 0x100
		}
		// Typical Windows volume roots let authenticated users add a direct child,
		// but no DELETE_CHILD or rights to mutate an existing protected child.
		if volumeRoot {
			allowed |= 0x6
		}
		if !trusted(sid) && mask&^allowed != 0 {
			return errors.New("non-admin principal can change this object")
		}
	}
	if protected && (sys&consoleFullMask != consoleFullMask || admin&consoleFullMask != consoleFullMask || users&consoleRXMask != consoleRXMask) {
		return errors.New("console ACL does not grant required permissions")
	}
	return nil
}

func expandConsoleFileRights(m uint32) uint32 {
	if m&0x80000000 != 0 {
		m |= 0x120089
	}
	if m&0x40000000 != 0 {
		m |= 0x120116
	}
	if m&0x20000000 != 0 {
		m |= 0x1200a0
	}
	if m&0x10000000 != 0 {
		m |= consoleFullMask
	}
	return m & 0x0fffffff
}
