
Name:           fuckgo
Version:        26.1
Release:        %autorelease
Summary:        Local command correction utility

License:        MIT
URL:            https://github.com/xNythal/fuckgo
Source0:        %{name}-%{version}.tar.gz

BuildRequires:  golang
BuildRequires:  rpmautospec

%global debug_package %{nil}

%description
A local command correction utility that finds likely corrections
for failed commands and executes them through shell integration.

%prep
%autosetup

%build
go build -trimpath -ldflags="-s -w" -o fuckgo .

%install
install -Dpm0755 fuckgo %{buildroot}%{_bindir}/fuckgo

%files
%{_bindir}/fuckgo
%license LICENSE
%doc README.md

%changelog
%autochangelog