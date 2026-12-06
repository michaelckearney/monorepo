//go:build !linux && !darwin

package securitykey

// localDevices are the security keys plugged in: none this build can reach.
func localDevices() ([]Device, error) {
	return nil, ErrNoUSB
}
