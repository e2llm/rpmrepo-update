# Rebuild with rpmbuild -bb rpmrepo-fixture.spec. The package contains one text file.
Name: rpmrepo-fixture
Version: 1.0
Release: 1
Summary: Test package for rpmrepo-update
License: MIT
BuildArch: noarch
Provides: rpmrepo-virtual = 1:2.0-3
Requires: rpmrepo-runtime >= 2:3.4-5

%description
An RPM for testing repository metadata and dependency resolution.

%install
mkdir -p %{buildroot}%{_datadir}/%{name}
echo fixture > %{buildroot}%{_datadir}/%{name}/message

%files
%{_datadir}/%{name}

%changelog
* Fri Dec 04 2026 Test Maintainer <maintainer@example.invalid> - 1.0-1
- Add the fixture.
