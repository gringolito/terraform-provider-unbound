#!/bin/sh
# Runs terraform, applying one change at a time: unbound-manager can lose a change when several arrive
# together (gringolito/unbound-manager#5). Once that is fixed, delete this file and the
# TF_ACC_TERRAFORM_PATH that names it in GNUmakefile.
#
# terraform-plugin-testing always passes its own -parallelism, which wins over TF_CLI_ARGS, so it is
# dropped here.
case $1 in
apply | destroy)
    command=$1
    shift
    for arg; do
        shift
        case $arg in -parallelism=*) ;; *) set -- "$@" "$arg" ;; esac
    done
    set -- "$command" -parallelism=1 "$@"
    ;;
esac

exec terraform "$@"
